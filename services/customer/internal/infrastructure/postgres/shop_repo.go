package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ShopRepo implements domain.ShopRepository.
type ShopRepo struct{ pool *pgxpool.Pool }

func NewShopRepo(pool *pgxpool.Pool) *ShopRepo { return &ShopRepo{pool: pool} }

func (r *ShopRepo) Settings(ctx context.Context, tenant uuid.UUID) (*domain.ShopSettings, error) {
	s := domain.DefaultShopSettings(tenant)
	err := r.pool.QueryRow(ctx, `SELECT enabled, mode, show_prices, pickup, delivery, greeting, terms, lead_hours, max_days, retention_days, delivery_pricing
		FROM shop_settings WHERE tenant_id=$1`, tenant).
		Scan(&s.Enabled, &s.Mode, &s.ShowPrices, &s.Pickup, &s.Delivery, &s.Greeting, &s.Terms, &s.LeadHours, &s.MaxDays, &s.RetentionDays, &s.DeliveryPricing)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("shop_repo: settings: %w", err)
	}
	if s.DeliveryPricing.Zones == nil {
		s.DeliveryPricing.Zones = []domain.ShopZone{}
	}
	return s, nil
}

func (r *ShopRepo) SaveSettings(ctx context.Context, actor uuid.UUID, s *domain.ShopSettings) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO shop_settings (tenant_id, enabled, mode, show_prices, pickup, delivery, greeting, terms, lead_hours, max_days, retention_days, updated_by, delivery_pricing)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (tenant_id) DO UPDATE SET enabled=$2, mode=$3, show_prices=$4, pickup=$5, delivery=$6, greeting=$7, terms=$8,
			lead_hours=$9, max_days=$10, retention_days=$11, updated_by=$12, delivery_pricing=$13, updated_at=NOW()`,
		s.TenantID, s.Enabled, s.Mode, s.ShowPrices, s.Pickup, s.Delivery, s.Greeting, s.Terms, s.LeadHours, s.MaxDays, s.RetentionDays, actor, s.DeliveryPricing)
	if err != nil {
		return fmt.Errorf("shop_repo: save settings: %w", err)
	}
	return nil
}

const shopOrderColumns = `o.id, o.tenant_id, o.number, o.operation_id, COALESCE(o.token,''), o.status, o.mode, o.language, o.name, o.company, o.email, o.phone,
	o.street, o.zip, o.city, o.country, o.fulfilment, o.delivery_street, o.delivery_zip, o.delivery_city, o.remark, o.starts_at, o.ends_at, o.days,
	o.prices_shown, o.kleinunternehmer, o.vat_rate, o.total_net, o.total_vat, o.total_gross, o.terms_text, o.terms_accepted_at, o.message, o.internal_note,
	o.customer_id, o.quote_id, o.quote_number, o.project_id, o.created_at, o.closed_at, o.anonymized_at, o.delivery_net, o.delivery_km,
	(SELECT COALESCE(json_agg(json_build_object('kind', i.kind, 'id', i.item_id, 'quantity', i.quantity, 'name', i.name, 'unit', i.unit,
		'unit_price_net', i.unit_price_net, 'included', i.included,
		'category', i.category, 'consumable', i.consumable, 'day_rate_net', i.day_rate_net) ORDER BY i.position), '[]') FROM shop_order_items i WHERE i.order_id=o.id)`

func scanShopOrder(row pgx.Row, extra ...any) (*domain.ShopOrder, error) {
	var o domain.ShopOrder
	var items []byte
	err := row.Scan(append([]any{&o.ID, &o.TenantID, &o.Number, &o.Operation, &o.Token, &o.Status, &o.Mode, &o.Language, &o.Name, &o.Company, &o.Email, &o.Phone,
		&o.Street, &o.Zip, &o.City, &o.Country, &o.Fulfilment, &o.DeliveryStreet, &o.DeliveryZip, &o.DeliveryCity, &o.Remark, &o.StartsAt, &o.EndsAt, &o.Days,
		&o.PricesShown, &o.Kleinunternehmer, &o.VatRate, &o.TotalNet, &o.TotalVat, &o.TotalGross, &o.TermsText, &o.TermsAcceptedAt, &o.Message, &o.InternalNote,
		&o.CustomerID, &o.QuoteID, &o.QuoteNumber, &o.ProjectID, &o.CreatedAt, &o.ClosedAt, &o.AnonymizedAt, &o.DeliveryNet, &o.DeliveryKm, &items}, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("shop_repo: order: %w", err)
	}
	if err := json.Unmarshal(items, &o.Items); err != nil {
		return nil, fmt.Errorf("shop_repo: items: %w", err)
	}
	return &o, nil
}

type shopQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func oneShopOrder(ctx context.Context, db shopQuerier, where string, args ...any) (*domain.ShopOrder, error) {
	return scanShopOrder(db.QueryRow(ctx, `SELECT `+shopOrderColumns+` FROM shop_orders o WHERE `+where, args...))
}

// Create numbers the order. The locked settings row makes counting, limits and
// repeated sending safe against each other.
func (r *ShopRepo) Create(ctx context.Context, o *domain.ShopOrder) (*domain.ShopOrder, error) {
	var stored *domain.ShopOrder
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var last int
		if err := tx.QueryRow(ctx, `SELECT last_number FROM shop_settings WHERE tenant_id=$1 AND enabled FOR UPDATE`, o.TenantID).Scan(&last); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperrors.ErrNotFound
			}
			return fmt.Errorf("shop_repo: lock settings: %w", err)
		}
		found, err := oneShopOrder(ctx, tx, `o.tenant_id=$1 AND o.operation_id=$2`, o.TenantID, o.Operation)
		if err == nil {
			stored = found
			return nil
		}
		if !errors.Is(err, apperrors.ErrNotFound) {
			return err
		}
		var company, person int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE lower(email)=lower($2)) FROM shop_orders
			WHERE tenant_id=$1 AND status IN ('open','quoted','confirming')`, o.TenantID, o.Email).Scan(&company, &person); err != nil {
			return fmt.Errorf("shop_repo: count open: %w", err)
		}
		if company >= domain.MaxOpenPerCompany || person >= domain.MaxOpenPerEmail {
			return domain.ErrShopLimit
		}
		if _, err := tx.Exec(ctx, `UPDATE shop_settings SET last_number=last_number+1 WHERE tenant_id=$1`, o.TenantID); err != nil {
			return fmt.Errorf("shop_repo: number: %w", err)
		}
		o.Number = fmt.Sprintf("WS-%d", last+1)
		if _, err := tx.Exec(ctx, `INSERT INTO shop_orders (id, tenant_id, number, operation_id, token, mode, name, company, email, phone, street, zip, city, country,
				fulfilment, delivery_street, delivery_zip, delivery_city, remark, starts_at, ends_at, days, prices_shown, kleinunternehmer, vat_rate,
				total_net, total_vat, total_gross, terms_text, terms_accepted_at, language, delivery_net, delivery_km, notice)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,'new')`,
			o.ID, o.TenantID, o.Number, o.Operation, o.Token, o.Mode, o.Name, o.Company, o.Email, o.Phone, o.Street, o.Zip, o.City, o.Country,
			o.Fulfilment, o.DeliveryStreet, o.DeliveryZip, o.DeliveryCity, o.Remark, o.StartsAt, o.EndsAt, o.Days, o.PricesShown, o.Kleinunternehmer, o.VatRate,
			o.TotalNet, o.TotalVat, o.TotalGross, o.TermsText, o.TermsAcceptedAt, o.Language, o.DeliveryNet, o.DeliveryKm); err != nil {
			return fmt.Errorf("shop_repo: insert order: %w", err)
		}
		for i, item := range o.Items {
			included, err := json.Marshal(item.Included)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO shop_order_items (order_id, position, kind, item_id, name, unit, quantity, unit_price_net, included, category, consumable, day_rate_net)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, o.ID, i+1, item.Kind, item.ID, item.Name, item.Unit, item.Quantity, item.UnitPriceNet, included,
				item.Category, item.Consumable, item.DayRateNet); err != nil {
				return fmt.Errorf("shop_repo: insert item: %w", err)
			}
		}
		if err := queueShopMail(ctx, tx, o.ID, domain.ShopMailReceived); err != nil {
			return err
		}
		stored, err = oneShopOrder(ctx, tx, `o.id=$1`, o.ID)
		return err
	})
	return stored, err
}

func queueShopMail(ctx context.Context, tx pgx.Tx, order uuid.UUID, kind string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO shop_mails (order_id, kind) VALUES ($1,$2) ON CONFLICT DO NOTHING`, order, kind); err != nil {
		return fmt.Errorf("shop_repo: queue mail: %w", err)
	}
	return nil
}

func (r *ShopRepo) FindOperation(ctx context.Context, tenant, operation uuid.UUID) (*domain.ShopOrder, error) {
	return oneShopOrder(ctx, r.pool, `o.tenant_id=$1 AND o.operation_id=$2`, tenant, operation)
}

func (r *ShopRepo) CustomerLanguage(ctx context.Context, tenant, id uuid.UUID) (code string, err error) {
	err = r.pool.QueryRow(ctx, `SELECT document_language FROM customers WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&code)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("shop_repo: customer language: %w", err)
	}
	return code, nil
}

func (r *ShopRepo) ByToken(ctx context.Context, tenant uuid.UUID, token string) (*domain.ShopOrder, error) {
	return oneShopOrder(ctx, r.pool, `o.tenant_id=$1 AND o.token=$2`, tenant, token)
}

// Withdraw is the customer taking the order back while the company has not confirmed it.
func (r *ShopRepo) Withdraw(ctx context.Context, tenant uuid.UUID, token string) (*domain.ShopOrder, error) {
	var order *domain.ShopOrder
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var id uuid.UUID
		var status string
		err := tx.QueryRow(ctx, `SELECT id, status FROM shop_orders WHERE tenant_id=$1 AND token=$2 FOR UPDATE`, tenant, token).Scan(&id, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("shop_repo: lock order: %w", err)
		}
		switch status {
		case domain.ShopCancelled:
		case domain.ShopOpen, domain.ShopQuoted:
			if _, err := tx.Exec(ctx, `UPDATE shop_orders SET status='cancelled', closed_at=NOW(), updated_at=NOW(), notice='withdrawn' WHERE id=$1`, id); err != nil {
				return fmt.Errorf("shop_repo: withdraw: %w", err)
			}
		default:
			return apperrors.Wrap(domain.ErrShopState, "Diese Bestellung kann nicht mehr zurückgezogen werden. Bitte rufen Sie uns an.")
		}
		order, err = oneShopOrder(ctx, tx, `o.id=$1`, id)
		return err
	})
	return order, err
}

func (r *ShopRepo) List(ctx context.Context, tenant uuid.UUID, filter domain.ShopOrderFilter) ([]domain.ShopOrder, int64, error) {
	where, args := `o.tenant_id=$1`, []any{tenant}
	switch filter.Group {
	case "":
	case domain.ShopOpen:
		where += ` AND o.status IN ('open','quoted','confirming')`
	default:
		where, args = where+` AND o.status=$2`, append(args, filter.Group)
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM shop_orders o WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("shop_repo: count: %w", err)
	}
	orders, err := r.query(ctx, where+fmt.Sprintf(` ORDER BY o.created_at DESC, o.id LIMIT %d OFFSET %d`, filter.PerPage, (filter.Page-1)*filter.PerPage), args...)
	return orders, total, err
}

func (r *ShopRepo) query(ctx context.Context, where string, args ...any) ([]domain.ShopOrder, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+shopOrderColumns+` FROM shop_orders o WHERE `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: orders: %w", err)
	}
	defer rows.Close()
	orders := []domain.ShopOrder{}
	for rows.Next() {
		order, err := scanShopOrder(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, *order)
	}
	return orders, rows.Err()
}

func (r *ShopRepo) Get(ctx context.Context, tenant, id uuid.UUID) (*domain.ShopOrder, error) {
	return oneShopOrder(ctx, r.pool, `o.tenant_id=$1 AND o.id=$2`, tenant, id)
}

func (r *ShopRepo) SaveNote(ctx context.Context, tenant, id uuid.UUID, note string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE shop_orders SET internal_note=$3, updated_at=NOW() WHERE tenant_id=$1 AND id=$2 AND anonymized_at IS NULL`, tenant, id, note)
	if err != nil {
		return fmt.Errorf("shop_repo: note: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// SameEmail suggests customers for an order; the person who accepts it decides.
func (r *ShopRepo) SameEmail(ctx context.Context, tenant uuid.UUID, email string) ([]*domain.Customer, error) {
	customers := []*domain.Customer{}
	if email = strings.TrimSpace(email); email == "" {
		return customers, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT `+customerColumns+` FROM customers WHERE tenant_id=$1 AND COALESCE(is_active,TRUE) AND anonymized_at IS NULL
		AND (lower(email)=lower($2) OR EXISTS (SELECT 1 FROM contacts p WHERE p.customer_id=customers.id AND p.tenant_id=customers.tenant_id AND lower(p.email)=lower($2)))
		ORDER BY lower(company_name), id LIMIT 10`, tenant, email)
	if err != nil {
		return nil, fmt.Errorf("shop_repo: same email: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		customer, err := scanCustomer(rows)
		if err != nil {
			return nil, fmt.Errorf("shop_repo: same email: %w", err)
		}
		customers = append(customers, customer)
	}
	return customers, rows.Err()
}
