package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const dunningSelect = `SELECT d.id, d.tenant_id, d.invoice_id, d.level, d.fee_cents, d.sent_at, d.status, COALESCE(d.notes,''),
	COALESCE(d.delivery,''), COALESCE(d.sent_to,''), d.created_at,
	COALESCE(i.invoice_number,''), i.customer_name, COALESCE(i.customer_email,''), i.total_gross-i.amount_paid-i.amount_credited-i.amount_discounted
	FROM dunning_entries d JOIN invoices i ON i.id=d.invoice_id AND i.tenant_id=d.tenant_id`

// DunningRepo implements domain.DunningRepository using PostgreSQL.
type DunningRepo struct{ db database.DBTX }

func scanDunning(row pgx.Row) (*domain.DunningEntry, error) {
	e := &domain.DunningEntry{}
	err := row.Scan(&e.ID, &e.TenantID, &e.InvoiceID, &e.Level, &e.FeeCents, &e.SentAt, &e.Status, &e.Notes,
		&e.Delivery, &e.SentTo, &e.CreatedAt, &e.InvoiceNumber, &e.CustomerName, &e.CustomerEmail, &e.Remaining)
	return e, translate(err)
}

func (r *DunningRepo) Create(ctx context.Context, e *domain.DunningEntry) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO dunning_entries (id, tenant_id, invoice_id, level, fee_cents, sent_at, status, notes, delivery, sent_to)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING created_at`,
		e.ID, e.TenantID, e.InvoiceID, e.Level, e.FeeCents, e.SentAt, e.Status, nilIfEmpty(e.Notes),
		nilIfEmpty(e.Delivery), nilIfEmpty(e.SentTo)).Scan(&e.CreatedAt))
}

func (r *DunningRepo) GetForUpdate(ctx context.Context, id, tenantID uuid.UUID) (*domain.DunningEntry, error) {
	return scanDunning(r.db.QueryRow(ctx, dunningSelect+` WHERE d.id=$1 AND d.tenant_id=$2 FOR UPDATE OF d`, id, tenantID))
}

func (r *DunningRepo) Update(ctx context.Context, e *domain.DunningEntry) error {
	return exec(ctx, r.db, `UPDATE dunning_entries SET status=$3, sent_at=$4, delivery=$5, sent_to=$6 WHERE id=$1 AND tenant_id=$2`,
		e.ID, e.TenantID, e.Status, e.SentAt, nilIfEmpty(e.Delivery), nilIfEmpty(e.SentTo))
}

func (r *DunningRepo) ListByInvoice(ctx context.Context, invoiceID, tenantID uuid.UUID) ([]*domain.DunningEntry, error) {
	rows, err := r.db.Query(ctx, dunningSelect+` WHERE d.invoice_id=$1 AND d.tenant_id=$2 ORDER BY d.created_at, d.id`, invoiceID, tenantID)
	return collect(rows, err, scanDunning)
}

func (r *DunningRepo) ListPending(ctx context.Context, tenantID uuid.UUID) ([]*domain.DunningEntry, error) {
	rows, err := r.db.Query(ctx, dunningSelect+` WHERE d.tenant_id=$1 AND d.status='pending' ORDER BY d.created_at, d.id`, tenantID)
	return collect(rows, err, scanDunning)
}

// ListOverdue liefert alle offenen Forderungen nach ihrem Fälligkeitstag.
func (r *DunningRepo) ListOverdue(ctx context.Context, tenantID uuid.UUID, today string) ([]*domain.Invoice, error) {
	rows, err := r.db.Query(ctx, invoiceSelect+` WHERE i.tenant_id=$1 AND i.invoice_type=ANY($2) AND i.status=ANY($3)
		AND i.total_gross>i.amount_paid+i.amount_credited+i.amount_discounted AND i.due_date < $4::date ORDER BY i.due_date, i.id`,
		tenantID, domain.PayableTypes, domain.OpenStatuses, today)
	return collect(rows, err, scanInvoice)
}

func (r *DunningRepo) GetConfig(ctx context.Context, tenantID uuid.UUID) (*domain.DunningConfig, error) {
	c := &domain.DunningConfig{}
	err := r.db.QueryRow(ctx, `SELECT id, tenant_id, reminder_days, dunning1_days, dunning2_days, reminder_fee, dunning1_fee, dunning2_fee, auto_send, created_at, updated_at
		FROM dunning_config WHERE tenant_id=$1`, tenantID).Scan(&c.ID, &c.TenantID, &c.ReminderDays, &c.Dunning1Days, &c.Dunning2Days,
		&c.ReminderFee, &c.Dunning1Fee, &c.Dunning2Fee, &c.AutoSend, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, translate(err)
	}
	return c, nil
}

func (r *DunningRepo) UpsertConfig(ctx context.Context, c *domain.DunningConfig) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO dunning_config (id, tenant_id, reminder_days, dunning1_days, dunning2_days, reminder_fee, dunning1_fee, dunning2_fee, auto_send)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (tenant_id) DO UPDATE SET reminder_days=EXCLUDED.reminder_days, dunning1_days=EXCLUDED.dunning1_days,
			dunning2_days=EXCLUDED.dunning2_days, reminder_fee=EXCLUDED.reminder_fee, dunning1_fee=EXCLUDED.dunning1_fee,
			dunning2_fee=EXCLUDED.dunning2_fee, auto_send=EXCLUDED.auto_send, updated_at=NOW()
		RETURNING id, created_at, updated_at`,
		c.ID, c.TenantID, c.ReminderDays, c.Dunning1Days, c.Dunning2Days, c.ReminderFee, c.Dunning1Fee, c.Dunning2Fee, c.AutoSend,
	).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt))
}
