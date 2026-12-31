package lending

import (
	"context"
	stderrors "errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const maxShares = 2000

// Share releases something for all partners or one, or excludes it.
type Share struct {
	ID        uuid.UUID  `json:"id"`
	PartnerID *uuid.UUID `json:"partner_id"`
	Kind      string     `json:"kind"`
	RefID     uuid.UUID  `json:"ref_id"`
	Label     string     `json:"label"`
	Excluded  bool       `json:"excluded"`
	// DayPrice is net in cents per piece and day and replaces the list price.
	DayPrice *int64 `json:"day_price"`
}

// PartnerTerms are the conditions for one partner.
type PartnerTerms struct {
	DiscountBP     int        `json:"discount_bp"`
	PriceOnRequest bool       `json:"price_on_request"`
	CustomerID     *uuid.UUID `json:"customer_id"`
}

// Settings of the own company.
type Settings struct {
	Enabled bool `json:"enabled"`
}

func (s *Service) Settings(ctx context.Context, tenant uuid.UUID) (*Settings, error) {
	settings := &Settings{}
	err := s.pool.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM federation_lending_settings WHERE tenant_id=$1),FALSE)`, tenant).Scan(&settings.Enabled)
	return settings, wrap("settings", err)
}

func (s *Service) SaveSettings(ctx context.Context, tenant, actor uuid.UUID, settings Settings) (*Settings, error) {
	_, err := s.pool.Exec(ctx, `INSERT INTO federation_lending_settings(tenant_id,enabled,updated_by) VALUES($1,$2,$3)
		ON CONFLICT(tenant_id) DO UPDATE SET enabled=$2,updated_by=$3,updated_at=NOW()`, tenant, settings.Enabled, actor)
	return &settings, wrap("save settings", err)
}

// open reports whether partners may see and request anything at all.
func (s *Service) open(ctx context.Context, db database.DBTX, tenant uuid.UUID) (bool, error) {
	var enabled bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM federation_lending_settings WHERE tenant_id=$1 AND enabled)`, tenant).Scan(&enabled); err != nil || !enabled {
		return false, wrap("settings", err)
	}
	return s.modules.on(ctx, tenant)
}

func scanShare(row pgx.CollectableRow) (share Share, err error) {
	err = row.Scan(&share.ID, &share.PartnerID, &share.Kind, &share.RefID, &share.Label, &share.Excluded, &share.DayPrice)
	return
}

const shareColumns = `id,partner_id,kind,ref_id,label,excluded,day_price`

func (s *Service) Shares(ctx context.Context, tenant uuid.UUID) ([]Share, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+shareColumns+` FROM federation_shares WHERE tenant_id=$1 ORDER BY LOWER(label),id LIMIT $2`, tenant, maxShares)
	if err != nil {
		return nil, wrap("shares", err)
	}
	shares, err := pgx.CollectRows(rows, scanShare)
	return shares, wrap("shares", err)
}

// SaveShare creates a rule or replaces the one for the same item and partner.
func (s *Service) SaveShare(ctx context.Context, tenant uuid.UUID, share Share) (*Share, error) {
	share.Label = strings.TrimSpace(share.Label)
	if share.Kind == kindStaff || share.Kind != "category" && !(Ref{share.Kind, share.RefID}).valid() || share.RefID == uuid.Nil || !validText(share.Label, 255, true) {
		return nil, bad("Bitte eine Kategorie, einen Gerätetyp, ein Gerät oder ein Set auswählen.")
	}
	if !validPrice(share.DayPrice) || share.DayPrice != nil && (share.Excluded || share.Kind == "category") {
		return nil, bad("Einen festen Tagespreis gibt es nur für Gerätetypen, Geräte und Sets.")
	}
	if share.PartnerID != nil {
		if err := s.ownPartner(ctx, tenant, *share.PartnerID); err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `INSERT INTO federation_shares(tenant_id,partner_id,kind,ref_id,label,excluded,day_price)
		SELECT $1,$2,$3,$4,$5,$6,$7 WHERE (SELECT COUNT(*) FROM federation_shares WHERE tenant_id=$1)<$8
		ON CONFLICT(tenant_id,partner_id,kind,ref_id) DO UPDATE SET label=$5,excluded=$6,day_price=$7 RETURNING `+shareColumns,
		tenant, share.PartnerID, share.Kind, share.RefID, share.Label, share.Excluded, share.DayPrice, maxShares)
	if err != nil {
		return nil, wrap("save share", err)
	}
	saved, err := pgx.CollectExactlyOneRow(rows, scanShare)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil, conflict("Es sind höchstens %d Freigaben möglich. Bitte ganze Kategorien freigeben.", maxShares)
	}
	return &saved, wrap("save share", err)
}

func (s *Service) DeleteShare(ctx context.Context, tenant, id uuid.UUID) error {
	done, err := s.pool.Exec(ctx, `DELETE FROM federation_shares WHERE tenant_id=$1 AND id=$2`, tenant, id)
	if err == nil && done.RowsAffected() == 0 {
		return errors.Wrap(errors.ErrNotFound, "Diese Freigabe gibt es nicht mehr.")
	}
	return wrap("delete share", err)
}

func (s *Service) ownPartner(ctx context.Context, tenant, partner uuid.UUID) error {
	var found bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM federation_partners WHERE tenant_id=$1 AND id=$2)`, tenant, partner).Scan(&found); err != nil {
		return wrap("partner", err)
	}
	if !found {
		return errors.Wrap(errors.ErrNotFound, "Partnerfirma nicht gefunden.")
	}
	return nil
}

func partnerTerms(ctx context.Context, db database.DBTX, tenant, partner uuid.UUID) (terms PartnerTerms, err error) {
	err = db.QueryRow(ctx, `SELECT discount_bp,price_on_request,customer_id FROM federation_lending_terms WHERE tenant_id=$1 AND partner_id=$2`, tenant, partner).
		Scan(&terms.DiscountBP, &terms.PriceOnRequest, &terms.CustomerID)
	if stderrors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return terms, wrap("terms", err)
}

func (s *Service) PartnerTerms(ctx context.Context, tenant, partner uuid.UUID) (*PartnerTerms, error) {
	if err := s.ownPartner(ctx, tenant, partner); err != nil {
		return nil, err
	}
	terms, err := partnerTerms(ctx, s.pool, tenant, partner)
	return &terms, err
}

// SavePartnerTerms stores the conditions. The customer is checked by the caller's token.
func (s *Service) SavePartnerTerms(ctx context.Context, caller Caller, partner uuid.UUID, terms PartnerTerms) (*PartnerTerms, error) {
	if terms.DiscountBP < 0 || terms.DiscountBP > 10000 {
		return nil, bad("Der Nachlass muss zwischen 0 und 100 Prozent liegen.")
	}
	if err := s.ownPartner(ctx, caller.TenantID, partner); err != nil {
		return nil, err
	}
	if terms.CustomerID != nil {
		if _, err := s.customer(ctx, caller, *terms.CustomerID); err != nil {
			return nil, err
		}
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO federation_lending_terms(tenant_id,partner_id,discount_bp,price_on_request,customer_id) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT(partner_id) DO UPDATE SET discount_bp=$3,price_on_request=$4,customer_id=$5,updated_at=NOW()`,
		caller.TenantID, partner, terms.DiscountBP, terms.PriceOnRequest, terms.CustomerID)
	return &terms, wrap("save terms", err)
}

// Item is what a partner learns about something released: never the whole stock,
// at most the quantity it asked for.
type Item struct {
	Ref
	Name      string    `json:"name"`
	Unit      string    `json:"unit"`
	Quantity  int       `json:"quantity"`
	Available int       `json:"available"`
	Pieces    int       `json:"pieces"`
	Price     *int64    `json:"price"`
	Contents  []content `json:"contents"`
}

// conditions are the rules and prices that apply to one partner.
type conditions struct {
	rules []shareRule
	fixed map[Ref]int64
	terms PartnerTerms
}

func loadConditions(ctx context.Context, db database.DBTX, tenant, partner uuid.UUID) (*conditions, error) {
	c := &conditions{rules: []shareRule{}, fixed: map[Ref]int64{}}
	var err error
	if c.terms, err = partnerTerms(ctx, db, tenant, partner); err != nil {
		return nil, err
	}
	// The rules for the partner come last, so their prices win.
	rows, err := db.Query(ctx, `SELECT `+shareColumns+` FROM federation_shares WHERE tenant_id=$1 AND (partner_id IS NULL OR partner_id=$2) ORDER BY partner_id NULLS FIRST`, tenant, partner)
	if err != nil {
		return nil, wrap("conditions", err)
	}
	shares, err := pgx.CollectRows(rows, scanShare)
	if err != nil {
		return nil, wrap("conditions", err)
	}
	for _, share := range shares {
		c.rules = append(c.rules, shareRule{share.Kind, share.RefID, share.Excluded})
		if share.DayPrice != nil {
			c.fixed[Ref{share.Kind, share.RefID}] = *share.DayPrice
		}
	}
	return c, nil
}

// price is net for one piece and the whole period; nil means on request.
func (c *conditions) price(o offered, days int) *int64 {
	var price int64
	if fixed, ok := c.fixed[o.Ref]; ok {
		price = fixed * int64(max(days, 1))
	} else if c.terms.PriceOnRequest || !o.Priced || o.Quantity < 1 {
		return nil
	} else {
		price = int64(math.Round(float64(o.TotalNet) / float64(o.Quantity) * float64(10000-c.terms.DiscountBP) / 10000))
	}
	if price > maxPrice {
		return nil
	}
	return &price
}

func (c *conditions) item(o offered, days int) Item {
	item := Item{Ref: o.Ref, Name: clip(o.Name, 255), Unit: clip(o.Unit, 20), Quantity: o.Quantity, Available: min(o.Available, o.Quantity), Pieces: o.pieces(), Price: c.price(o, days), Contents: o.Included}
	if item.Contents == nil {
		item.Contents = []content{}
	}
	return item
}

func clip(text string, limit int) string {
	if runes := []rune(strings.TrimSpace(text)); len(runes) > limit {
		return string(runes[:limit])
	}
	return strings.TrimSpace(text)
}

func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("lending: %s: %w", what, err)
}

// Preview shows one page of what a partner finds for a period.
func (s *Service) Preview(ctx context.Context, tenant, partner uuid.UUID, q Query) (*Found, error) {
	if err := q.check(); err != nil {
		return nil, err
	}
	if err := s.ownPartner(ctx, tenant, partner); err != nil {
		return nil, err
	}
	return s.find(ctx, s.pool, tenant, partner, q)
}

// find lists what the rules release for the partner.
func (s *Service) find(ctx context.Context, db database.DBTX, tenant, partner uuid.UUID, q Query) (*Found, error) {
	c, err := loadConditions(ctx, db, tenant, partner)
	if err != nil {
		return nil, err
	}
	answer, err := s.services.offer(ctx, offerRequest{TenantID: tenant, Shares: c.rules, Search: q.Search, Quantity: q.Quantity, Page: q.Page, PerPage: searchPage}, q.From, q.Until)
	if err != nil {
		return nil, err
	}
	found := &Found{Items: []Item{}, Total: answer.Total}
	for _, line := range answer.Lines {
		if line.Found && line.pieces() > 0 {
			found.Items = append(found.Items, c.item(line, answer.Days))
		}
	}
	return found, nil
}

// assess checks positions against the rules and says what they cost. Whatever is
// not released does not exist for the partner.
func (s *Service) assess(ctx context.Context, db database.DBTX, tenant, partner uuid.UUID, from, until time.Time, lines []Line) ([]Item, *offer, error) {
	c, err := loadConditions(ctx, db, tenant, partner)
	if err != nil {
		return nil, nil, err
	}
	req := offerRequest{TenantID: tenant, Shares: c.rules}
	for _, line := range lines {
		req.Lines = append(req.Lines, offerLine{line.Ref, line.Quantity})
	}
	answer, err := s.services.offer(ctx, req, from, until)
	if err != nil {
		return nil, nil, err
	}
	items := make([]Item, len(lines))
	for i, line := range answer.Lines {
		if line.Found && line.pieces() > 0 {
			items[i] = c.item(line, answer.Days)
		}
	}
	return items, answer, nil
}
