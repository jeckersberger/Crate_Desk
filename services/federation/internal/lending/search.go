package lending

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

const (
	kindSearch  = "loan.search"
	kindQuote   = "loan.quote"
	kindRequest = "loan.request"
	kindState   = "loan.state"

	searchPage = 25
	// maxAsked partners are asked at the same time.
	maxAsked = 20
)

// Query is a search for a period with exact times.
type Query struct {
	From     time.Time `json:"from"`
	Until    time.Time `json:"until"`
	Search   string    `json:"search"`
	Quantity int       `json:"quantity"`
	Page     int       `json:"page"`
}

func (q *Query) check() error {
	period := Terms{From: q.From, Until: q.Until, Lines: []Line{{Ref: Ref{"type", uuid.Max}, Name: "-", Unit: "-", Quantity: 1, Pieces: 1}}}
	if err := period.check(); err != nil {
		return err
	}
	q.From, q.Until, q.Search = period.From, period.Until, strings.TrimSpace(q.Search)
	if q.Quantity < 1 || q.Quantity > maxQuantity || q.Page < 0 || q.Page > 1000 || !validText(q.Search, 100, false) {
		return bad("Bitte eine Menge von 1 bis %d und höchstens 100 Zeichen Suchtext angeben.", maxQuantity)
	}
	q.Page = max(q.Page, 1)
	return nil
}

// Found is the answer of one company.
type Found struct {
	Items []Item `json:"items"`
	Total int64  `json:"total"`
}

// PartnerResult is what one partner answered, or why it did not.
type PartnerResult struct {
	PartnerID   uuid.UUID `json:"partner_id"`
	PartnerName string    `json:"partner_name"`
	Items       []Item    `json:"items"`
	Total       int64     `json:"total"`
	Error       string    `json:"error"`
}

const closedText = "Diese Firma gibt derzeit keine Geräte für Partner frei."

func refusal(err error) error {
	var known *errors.AppError
	if stderrors.As(err, &known) && known.HTTPStatus == 400 {
		return peer.Reject(known.Message)
	}
	return err
}

func readable(payload json.RawMessage, target any) error {
	if json.Unmarshal(payload, target) != nil {
		return peer.Reject("Die Nachricht ist unlesbar.")
	}
	return nil
}

// onSearch answers the search of a partner.
func (s *Service) onSearch(ctx context.Context, tx pgx.Tx, partner peer.Partner, payload json.RawMessage) (any, error) {
	var q Query
	if err := readable(payload, &q); err != nil {
		return nil, err
	}
	if err := q.check(); err != nil {
		return nil, refusal(err)
	}
	if err := s.requireOpen(ctx, tx, partner.TenantID); err != nil {
		return nil, err
	}
	return s.find(ctx, tx, partner.TenantID, partner.ID, q)
}

func (s *Service) requireOpen(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	open, err := s.open(ctx, tx, tenant)
	if err == nil && !open {
		err = peer.Reject(closedText)
	}
	return err
}

// quoteRequest asks what positions cost in a period.
type quoteRequest struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
	Lines []Line    `json:"lines"`
}

func (s *Service) onQuote(ctx context.Context, tx pgx.Tx, partner peer.Partner, payload json.RawMessage) (any, error) {
	var q quoteRequest
	if err := readable(payload, &q); err != nil {
		return nil, err
	}
	terms := Terms{From: q.From, Until: q.Until, Lines: q.Lines}
	if err := terms.check(); err != nil {
		return nil, refusal(err)
	}
	if terms.staff() {
		return nil, peer.Reject("Die Nachricht ist ungültig.")
	}
	if err := s.requireOpen(ctx, tx, partner.TenantID); err != nil {
		return nil, err
	}
	items, _, err := s.assess(ctx, tx, partner.TenantID, partner.ID, terms.From, terms.Until, terms.Lines)
	return items, err
}

// believable drops what a partner must not send, instead of trusting its answer.
func believable(items []Item, quantity int) []Item {
	result := []Item{}
	seen := map[Ref]bool{}
	for _, item := range items[:min(len(items), maxLines)] {
		if !item.valid() || item.Kind == kindStaff || seen[item.Ref] || !validText(item.Name, 255, true) || !validText(item.Unit, 20, true) || !validPrice(item.Price) ||
			item.Pieces < 1 || item.Pieces > maxPieces || len(item.Contents) > 200 {
			continue
		}
		seen[item.Ref] = true
		item.Available = min(max(item.Available, 0), quantity)
		item.Contents = slices.DeleteFunc(item.Contents, func(c content) bool {
			return !validText(c.Name, 255, true) || !validText(c.Unit, 20, false) || c.Quantity < 1 || c.Quantity > maxPieces
		})
		result = append(result, item)
	}
	return result
}

// Search asks all connected partners, or the given ones, at the same time. Who
// does not answer is named.
func (s *Service) Search(ctx context.Context, tenant uuid.UUID, q Query, partners []uuid.UUID) ([]PartnerResult, error) {
	if err := q.check(); err != nil {
		return nil, err
	}
	if len(partners) > maxAsked {
		return nil, bad("Bitte höchstens %d Partner auf einmal fragen.", maxAsked)
	}
	if partners == nil {
		partners = []uuid.UUID{}
	}
	rows, err := s.pool.Query(ctx, `SELECT p.id,p.partner_name FROM federation_partners p JOIN federation_connections c ON c.partner_id=p.id AND c.disconnected_at IS NULL
		WHERE p.tenant_id=$1 AND p.status='active' AND (cardinality($2::uuid[])=0 OR p.id=ANY($2)) ORDER BY LOWER(p.partner_name),p.id LIMIT $3`, tenant, partners, maxAsked)
	if err != nil {
		return nil, wrap("search", err)
	}
	results, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r PartnerResult, err error) {
		err = row.Scan(&r.PartnerID, &r.PartnerName)
		r.Items = []Item{}
		return
	})
	if err != nil {
		return nil, wrap("search", err)
	}
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			r := &results[i]
			var found Found
			if err := s.link.Call(ctx, peer.Partner{TenantID: tenant, ID: r.PartnerID}, kindSearch, q, &found); err != nil {
				r.Error = s.explain(err)
				return
			}
			r.Items, r.Total = believable(found.Items, q.Quantity), min(max(found.Total, 0), 1e6)
		})
	}
	wg.Wait()
	return results, nil
}

func (s *Service) explain(err error) string {
	var known *errors.AppError
	if stderrors.As(err, &known) {
		return known.Message
	}
	s.logger.Error().Err(err).Msg("partner not asked")
	return "Der Partner konnte nicht gefragt werden. Bitte später erneut versuchen."
}

// Quote asks the partner of a loan what other terms would cost.
func (s *Service) Quote(ctx context.Context, tenant, id uuid.UUID, wanted Terms) (*Terms, error) {
	loan, err := load(ctx, s.pool, tenant, id, false)
	if err != nil {
		return nil, err
	}
	if loan.Role != roleBorrower {
		return nil, errLoanNotFound
	}
	if err := wanted.complete(loan); err != nil {
		return nil, err
	}
	if wanted.samePeriod(loan.Terms) || wanted.staff() { // nobody has a price list for people
		loan.keepPrices(&wanted)
		return &wanted, nil
	}
	items := []Item{}
	if err := s.link.Call(ctx, loan.partner(), kindQuote, quoteRequest{wanted.From, wanted.Until, wanted.Lines}, &items); err != nil {
		return nil, err
	}
	for i := range wanted.Lines {
		if i >= len(items) || items[i].Ref != wanted.Lines[i].Ref || !validPrice(items[i].Price) {
			return nil, conflict("Der Partner gibt „%s“ nicht mehr frei.", wanted.Lines[i].Name)
		}
		wanted.Lines[i].Price = items[i].Price
	}
	return &wanted, nil
}

func (l *Loan) partner() peer.Partner {
	return peer.Partner{TenantID: l.TenantID, ID: l.PartnerID, Name: l.PartnerName}
}

// complete fills in names and contents that the loan already knows, so that a
// change only has to name positions and quantities.
func (t *Terms) complete(l *Loan) error {
	for i, line := range t.Lines {
		var known *Line
		for _, terms := range []*Terms{l.Wish, &l.Terms, l.Proposal} {
			if terms != nil && known == nil {
				known = terms.line(line.Ref)
			}
		}
		if known == nil {
			return bad("Weitere Geräte bitte als neue Leihe anfragen.")
		}
		price := line.Price
		t.Lines[i] = *known
		t.Lines[i].Quantity, t.Lines[i].Price, t.Lines[i].Seen = line.Quantity, price, nil
	}
	return t.check()
}

// keepPrices takes over the agreed prices as long as the period stays the same.
// A price for people counts for the whole period; after a change it is open.
func (l *Loan) keepPrices(t *Terms) {
	for i := range t.Lines {
		if known := l.Terms.line(t.Lines[i].Ref); known != nil && (!t.staff() || t.Lines[i].Price == nil && t.samePeriod(l.Terms)) {
			t.Lines[i].Price = known.Price
		}
	}
}
