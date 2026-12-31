package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// ItemRepo implements domain.InvoiceItemRepository using PostgreSQL.
type ItemRepo struct{ db database.DBTX }

// sectionOrder ordnet Positionen nach Abschnitt und Kategorie; ohne Abschnitt zählen sie zu den weiteren Leistungen.
const sectionOrder = `COALESCE(array_position(ARRAY['rental','consumable','staff','transport'], section), 5), MIN(position) OVER (PARTITION BY section, category)`

func scanInvoiceItem(row pgx.Row) (*domain.InvoiceItem, error) {
	item, thousandths, duration := &domain.InvoiceItem{}, int64(0), int64(0)
	err := row.Scan(&item.ID, &item.TenantID, &item.InvoiceID, &item.Description, &thousandths, &item.Unit,
		&item.UnitPrice, &item.VatRate, &item.DiscountPct, &item.Position, &item.EquipmentID, &item.Section, &item.Category, &item.Contents, &duration, &item.DurationUnit, &item.DurationRate, &item.CreatedAt, &item.UpdatedAt)
	item.Quantity, item.Duration = domain.QuantityFromThousandths(thousandths), domain.QuantityFromThousandths(duration)
	return item, err
}

func (r *ItemRepo) Create(ctx context.Context, item *domain.InvoiceItem) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO invoice_items (id, tenant_id, invoice_id, description, quantity, unit, unit_price, vat_rate, discount_pct, position, equipment_id, section, category, contents, duration, duration_unit, duration_rate)
		VALUES ($1,$2,$3,$4,$5::bigint/1000.0,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::bigint/1000.0,$16,$17) RETURNING created_at, updated_at`,
		item.ID, item.TenantID, item.InvoiceID, item.Description, item.Quantity.Thousandths(), item.Unit, item.UnitPrice,
		item.VatRate, item.DiscountPct, item.Position, item.EquipmentID,
		item.Section, item.Category, item.Contents, item.Duration.Thousandths(), item.DurationUnit, item.DurationRate).Scan(&item.CreatedAt, &item.UpdatedAt))
}

func (r *ItemRepo) ListByInvoice(ctx context.Context, invoiceID, tenantID uuid.UUID) ([]*domain.InvoiceItem, error) {
	rows, err := r.db.Query(ctx, `SELECT id, tenant_id, invoice_id, description, (quantity*1000)::bigint, unit, unit_price, vat_rate, discount_pct, position, equipment_id, section, category, contents, (duration*1000)::bigint, duration_unit, duration_rate, created_at, updated_at
		FROM invoice_items WHERE invoice_id=$1 AND tenant_id=$2 ORDER BY `+sectionOrder+`, position, created_at, id`, invoiceID, tenantID)
	return collect(rows, err, scanInvoiceItem)
}

func (r *ItemRepo) Delete(ctx context.Context, id, invoiceID, tenantID uuid.UUID) error {
	return exec(ctx, r.db, `DELETE FROM invoice_items WHERE id=$1 AND invoice_id=$2 AND tenant_id=$3`, id, invoiceID, tenantID)
}

func (r *ItemRepo) DeleteAllByInvoice(ctx context.Context, invoiceID, tenantID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM invoice_items WHERE invoice_id=$1 AND tenant_id=$2`, invoiceID, tenantID)
	return translate(err)
}
