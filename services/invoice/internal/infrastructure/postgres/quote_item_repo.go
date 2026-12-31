package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// QuoteItemRepo implements domain.QuoteItemRepository using PostgreSQL.
type QuoteItemRepo struct{ db database.DBTX }

func scanQuoteItem(row pgx.Row) (*domain.QuoteItem, error) {
	item, thousandths, duration := &domain.QuoteItem{}, int64(0), int64(0)
	var kind *string
	var article *uuid.UUID
	err := row.Scan(&item.ID, &item.TenantID, &item.QuoteID, &item.Description, &thousandths, &item.Unit,
		&item.UnitPrice, &item.VatRate, &item.DiscountPct, &item.Position, &item.EquipmentID, &kind, &article, &item.Section, &item.Category, &item.Contents, &duration, &item.DurationUnit, &item.DurationRate, &item.CreatedAt, &item.UpdatedAt)
	item.Quantity, item.Duration = domain.QuantityFromThousandths(thousandths), domain.QuantityFromThousandths(duration)
	if kind != nil && article != nil {
		item.Article = &domain.ArticleRef{Kind: *kind, ID: *article}
	}
	return item, err
}

func (r *QuoteItemRepo) Create(ctx context.Context, item *domain.QuoteItem) error {
	var kind *string
	var article *uuid.UUID
	if item.Article != nil {
		kind, article = &item.Article.Kind, &item.Article.ID
	}
	return translate(r.db.QueryRow(ctx, `INSERT INTO quote_items (id, tenant_id, quote_id, description, quantity, unit, unit_price, vat_rate, discount_pct, position, equipment_id, article_kind, article_id, section, category, contents, duration, duration_unit, duration_rate)
		VALUES ($1,$2,$3,$4,$5::bigint/1000.0,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17::bigint/1000.0,$18,$19) RETURNING created_at, updated_at`,
		item.ID, item.TenantID, item.QuoteID, item.Description, item.Quantity.Thousandths(), item.Unit, item.UnitPrice,
		item.VatRate, item.DiscountPct, item.Position, item.EquipmentID, kind, article,
		item.Section, item.Category, item.Contents, item.Duration.Thousandths(), item.DurationUnit, item.DurationRate).Scan(&item.CreatedAt, &item.UpdatedAt))
}

func (r *QuoteItemRepo) ListByQuote(ctx context.Context, quoteID, tenantID uuid.UUID) ([]*domain.QuoteItem, error) {
	rows, err := r.db.Query(ctx, `SELECT id, tenant_id, quote_id, description, (quantity*1000)::bigint, unit, unit_price, vat_rate, COALESCE(discount_pct,0), position, equipment_id, article_kind, article_id, section, category, contents, (duration*1000)::bigint, duration_unit, duration_rate, created_at, updated_at
		FROM quote_items WHERE quote_id=$1 AND tenant_id=$2 ORDER BY `+sectionOrder+`, position, created_at, id`, quoteID, tenantID)
	return collect(rows, err, scanQuoteItem)
}

func (r *QuoteItemRepo) Delete(ctx context.Context, id, quoteID, tenantID uuid.UUID) error {
	return exec(ctx, r.db, `DELETE FROM quote_items WHERE id=$1 AND quote_id=$2 AND tenant_id=$3`, id, quoteID, tenantID)
}

func (r *QuoteItemRepo) DeleteAllByQuote(ctx context.Context, quoteID, tenantID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM quote_items WHERE quote_id=$1 AND tenant_id=$2`, quoteID, tenantID)
	return translate(err)
}
