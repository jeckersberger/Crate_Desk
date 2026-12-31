package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// deducts prüft, ob die Schlussrechnung f den Beleg i abzieht.
const deducts = `f.deductions @> jsonb_build_array(jsonb_build_object('invoice_id', i.id))`

func (r *InvoiceRepo) ListLinked(ctx context.Context, originalID, tenantID uuid.UUID, invoiceType string) ([]*domain.Invoice, error) {
	rows, err := r.db.Query(ctx, invoiceSelect+` WHERE i.original_invoice_id=$1 AND i.tenant_id=$2 AND i.invoice_type=$3 AND i.status<>'cancelled'
		ORDER BY i.invoice_date, i.invoice_number, i.created_at`, originalID, tenantID, invoiceType)
	return collect(rows, err, scanInvoice)
}

func (r *InvoiceRepo) ListOpenAdvances(ctx context.Context, inv *domain.Invoice) ([]*domain.Invoice, error) {
	base := inv.ID
	if inv.OriginalInvoiceID != nil {
		base = *inv.OriginalInvoiceID
	}
	rows, err := r.db.Query(ctx, invoiceSelect+` WHERE i.tenant_id=$1 AND i.invoice_type IN ('partial','advance') AND i.status NOT IN ('draft','cancelled')
		AND (i.original_invoice_id=$2 OR i.project_id=$3 AND (i.customer_id=$4 OR lower(btrim(i.customer_name))=lower(btrim($5::text))))
		AND NOT EXISTS (SELECT 1 FROM invoices f WHERE f.tenant_id=i.tenant_id AND f.invoice_type='final' AND f.status<>'cancelled' AND f.id<>$6 AND `+deducts+`)
		ORDER BY i.invoice_date, i.invoice_number`, inv.TenantID, base, inv.ProjectID, inv.CustomerID, inv.CustomerName, inv.ID)
	return collect(rows, err, scanInvoice)
}

func (r *InvoiceRepo) DeductedIn(ctx context.Context, id, tenantID uuid.UUID) (*domain.Invoice, error) {
	rows, err := r.db.Query(ctx, invoiceSelect+` WHERE i.tenant_id=$2 AND i.invoice_type='final' AND i.status NOT IN ('draft','cancelled')
		AND i.deductions @> jsonb_build_array(jsonb_build_object('invoice_id', $1::uuid)) LIMIT 1`, id, tenantID)
	finals, err := collect(rows, err, scanInvoice)
	if err != nil || len(finals) == 0 {
		return nil, err
	}
	return finals[0], nil
}

func (r *InvoiceRepo) ListRelated(ctx context.Context, id, tenantID uuid.UUID) ([]*domain.Invoice, error) {
	rows, err := r.db.Query(ctx, invoiceSelect+` JOIN invoices f ON f.id=$1 AND f.tenant_id=$2
		WHERE i.tenant_id=$2 AND i.id<>f.id AND (i.original_invoice_id=f.id OR i.id=f.original_invoice_id OR `+deducts+`
			OR i.invoice_type='final' AND i.deductions @> jsonb_build_array(jsonb_build_object('invoice_id', f.id)))
		ORDER BY i.invoice_date, i.created_at, i.id LIMIT 200`, id, tenantID)
	return collect(rows, err, scanInvoice)
}
