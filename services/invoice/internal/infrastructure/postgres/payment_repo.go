package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// PaymentRepo implements domain.PaymentRepository using PostgreSQL.
type PaymentRepo struct{ db database.DBTX }

func (r *PaymentRepo) Create(ctx context.Context, p *domain.Payment) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO payments (id, tenant_id, invoice_id, amount, payment_date, payment_method, reference, reverses_payment_id, bank_transaction_id, discount, discount_vat)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING created_at`,
		p.ID, p.TenantID, p.InvoiceID, p.Amount, p.PaymentDate, p.PaymentMethod, nilIfEmpty(p.Reference), p.ReversesPaymentID, p.BankTransactionID, p.Discount, p.DiscountVat).Scan(&p.CreatedAt))
}

const paymentColumns = `p.id, p.tenant_id, p.invoice_id, p.amount, to_char(p.payment_date,'YYYY-MM-DD'), p.payment_method, COALESCE(p.reference,''), p.created_at,
	p.reverses_payment_id, EXISTS (SELECT 1 FROM payments o WHERE o.reverses_payment_id=p.id AND o.tenant_id=p.tenant_id), p.bank_transaction_id, p.discount, p.discount_vat`

const paymentSelect = `SELECT ` + paymentColumns + ` FROM payments p`

func scanPayment(row pgx.Row) (*domain.Payment, error) {
	p := &domain.Payment{}
	err := row.Scan(&p.ID, &p.TenantID, &p.InvoiceID, &p.Amount, &p.PaymentDate, &p.PaymentMethod, &p.Reference, &p.CreatedAt,
		&p.ReversesPaymentID, &p.Reversed, &p.BankTransactionID, &p.Discount, &p.DiscountVat)
	return p, translate(err)
}

func (r *PaymentRepo) GetByID(ctx context.Context, id, invoiceID, tenantID uuid.UUID) (*domain.Payment, error) {
	return scanPayment(r.db.QueryRow(ctx, paymentSelect+` WHERE p.id=$1 AND p.invoice_id=$2 AND p.tenant_id=$3`, id, invoiceID, tenantID))
}

func (r *PaymentRepo) ListByInvoice(ctx context.Context, invoiceID, tenantID uuid.UUID) ([]*domain.Payment, error) {
	rows, err := r.db.Query(ctx, paymentSelect+` WHERE p.invoice_id=$1 AND p.tenant_id=$2 ORDER BY p.created_at, p.payment_date`, invoiceID, tenantID)
	return collect(rows, err, scanPayment)
}

func (r *PaymentRepo) ListByPeriod(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.PaymentEntry, error) {
	rows, err := r.db.Query(ctx, `SELECT `+paymentColumns+`, COALESCE(i.invoice_number,''), i.invoice_type, COALESCE(i.customer_name,'')
		FROM payments p JOIN invoices i ON i.id=p.invoice_id AND i.tenant_id=p.tenant_id
		WHERE p.tenant_id=$1 AND p.payment_date BETWEEN $2::date AND $3::date ORDER BY p.payment_date, p.created_at, p.id`, tenantID, from, to)
	return collect(rows, err, func(row pgx.Row) (*domain.PaymentEntry, error) {
		p := &domain.PaymentEntry{}
		err := row.Scan(&p.ID, &p.TenantID, &p.InvoiceID, &p.Amount, &p.PaymentDate, &p.PaymentMethod, &p.Reference, &p.CreatedAt,
			&p.ReversesPaymentID, &p.Reversed, &p.BankTransactionID, &p.Discount, &p.DiscountVat, &p.InvoiceNumber, &p.InvoiceType, &p.CustomerName)
		return p, translate(err)
	})
}
