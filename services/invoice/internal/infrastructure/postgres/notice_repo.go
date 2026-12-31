package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// NoticeRepo implements domain.NoticeRepository using PostgreSQL.
type NoticeRepo struct{ db database.DBTX }

func NewNoticeRepo(db database.DBTX) *NoticeRepo { return &NoticeRepo{db} }

// OpenAnswers liefert die ältesten zuerst. Was nach 30 Tagen nicht zustellbar war, bleibt liegen.
func (r *NoticeRepo) OpenAnswers(ctx context.Context) ([]domain.QuoteAnswer, error) {
	rows, err := r.db.Query(ctx, `SELECT id, tenant_id, quote_number, customer_name, customer_response, COALESCE(customer_response_message,'')
		FROM quotes WHERE customer_response IS NOT NULL AND response_notified_at IS NULL AND customer_response_at > NOW() - INTERVAL '30 days'
		ORDER BY customer_response_at LIMIT 50`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.QuoteAnswer])
}

func (r *NoticeRepo) AnswerNotified(ctx context.Context, quoteID, tenantID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `UPDATE quotes SET response_notified_at=NOW() WHERE id=$1 AND tenant_id=$2`, quoteID, tenantID)
	return err
}

// Overdue zählt nach denselben Regeln wie die Liste im Mahnwesen.
func (r *NoticeRepo) Overdue(ctx context.Context, today string) ([]domain.OverdueSummary, error) {
	rows, err := r.db.Query(ctx, `SELECT tenant_id, COUNT(*), TO_CHAR(MIN(due_date),'YYYY-MM-DD') FROM invoices
		WHERE invoice_type=ANY($1) AND status=ANY($2) AND total_gross>amount_paid+amount_credited+amount_discounted AND due_date < $3::date GROUP BY tenant_id ORDER BY tenant_id`,
		domain.PayableTypes, domain.OpenStatuses, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.OverdueSummary])
}

var _ domain.NoticeRepository = (*NoticeRepo)(nil)
