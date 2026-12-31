package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

const incomingColumns = `i.id, i.tenant_id, i.file_name, octet_length(i.content), i.mime_type, i.invoice_number, i.seller_name,
	to_char(i.issue_date,'YYYY-MM-DD'), COALESCE(to_char(i.due_date,'YYYY-MM-DD'),''), i.gross, i.currency, i.type_code, i.created_at,
	ARRAY(SELECT e.id FROM expenses e WHERE e.incoming_invoice_id = i.id AND e.tenant_id = i.tenant_id AND e.status <> 'cancelled' ORDER BY e.vat_rate DESC, e.id)`

// IncomingRepo implementiert domain.IncomingInvoiceRepository.
type IncomingRepo struct {
	pool *pgxpool.Pool
}

func NewIncomingRepo(pool *pgxpool.Pool) *IncomingRepo { return &IncomingRepo{pool: pool} }

func incomingFields(i *domain.IncomingInvoice) []any {
	return []any{&i.ID, &i.TenantID, &i.FileName, &i.FileSize, &i.MimeType, &i.Number, &i.Seller, &i.IssueDate, &i.DueDate,
		&i.Gross, &i.Currency, &i.TypeCode, &i.CreatedAt, &i.ExpenseIDs}
}

func incomingError(action string, err error) error {
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return apperrors.ErrNotFound
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return domain.Conflict("Diese Datei wurde bereits hochgeladen.")
	}
	return fmt.Errorf("incoming_repo: %s: %w", action, err)
}

func (r *IncomingRepo) Create(ctx context.Context, i *domain.IncomingInvoice) error {
	document, err := json.Marshal(i.Document)
	if err != nil {
		return incomingError("encode", err)
	}
	return incomingError("create", r.pool.QueryRow(ctx, `INSERT INTO incoming_invoices
		(id, tenant_id, file_name, mime_type, content, sha256, document, invoice_number, seller_name, issue_date, due_date, gross, currency, type_code, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING created_at`,
		i.ID, i.TenantID, i.FileName, i.MimeType, i.Content, i.SHA256, string(document), i.Number, i.Seller, i.IssueDate, nilIfEmpty(i.DueDate),
		i.Gross, i.Currency, i.TypeCode, i.CreatedBy).Scan(&i.CreatedAt))
}

func (r *IncomingRepo) List(ctx context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.IncomingInvoice, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM incoming_invoices WHERE tenant_id = $1`, tenantID).Scan(&total); err != nil {
		return nil, 0, incomingError("count", err)
	}
	rows, err := r.pool.Query(ctx, `SELECT `+incomingColumns+` FROM incoming_invoices i WHERE i.tenant_id = $1
		ORDER BY i.created_at DESC, i.id LIMIT $2 OFFSET $3`, tenantID, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, incomingError("list", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.IncomingInvoice, error) {
		invoice := &domain.IncomingInvoice{}
		return invoice, row.Scan(incomingFields(invoice)...)
	})
	return items, total, incomingError("list", err)
}

// GetByID zählt zusätzlich Rechnungen und Ausgaben mit gleicher Nummer und gleichem Lieferanten.
func (r *IncomingRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.IncomingInvoice, error) {
	invoice, document := &domain.IncomingInvoice{Document: &einvoice.Document{}}, []byte{}
	err := r.pool.QueryRow(ctx, `SELECT `+incomingColumns+`, i.document,
		(SELECT COUNT(*) FROM incoming_invoices o WHERE o.tenant_id = i.tenant_id AND o.id <> i.id AND o.invoice_number = i.invoice_number AND lower(o.seller_name) = lower(i.seller_name))
		+ (SELECT COUNT(*) FROM expenses e WHERE e.tenant_id = i.tenant_id AND e.incoming_invoice_id IS NULL AND e.status <> 'cancelled' AND e.receipt_number = i.invoice_number AND lower(e.vendor) = lower(i.seller_name))
		FROM incoming_invoices i WHERE i.id = $1 AND i.tenant_id = $2`, id, tenantID).Scan(append(incomingFields(invoice), &document, &invoice.Duplicates)...)
	if err == nil {
		err = json.Unmarshal(document, invoice.Document)
	}
	if err != nil {
		return nil, incomingError("get", err)
	}
	return invoice, nil
}

func (r *IncomingRepo) GetContent(ctx context.Context, id, tenantID uuid.UUID) (*domain.IncomingInvoice, error) {
	invoice := &domain.IncomingInvoice{}
	err := r.pool.QueryRow(ctx, `SELECT `+incomingColumns+`, i.content FROM incoming_invoices i WHERE i.id = $1 AND i.tenant_id = $2`, id, tenantID).
		Scan(append(incomingFields(invoice), &invoice.Content)...)
	if err != nil {
		return nil, incomingError("content", err)
	}
	return invoice, nil
}

func (r *IncomingRepo) Adopt(ctx context.Context, id, tenantID uuid.UUID, expenses []*domain.Expense) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// Die Zeilensperre verhindert, dass zwei gleichzeitige Übernahmen doppelte Ausgaben anlegen.
		var locked uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM incoming_invoices WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenantID).Scan(&locked); err != nil {
			return err
		}
		var adopted bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM expenses WHERE incoming_invoice_id = $1 AND tenant_id = $2 AND status <> 'cancelled')`, id, tenantID).Scan(&adopted); err != nil {
			return err
		}
		if adopted {
			return domain.Conflict("Diese Rechnung wurde bereits als Ausgabe übernommen.")
		}
		for _, expense := range expenses {
			if err := insertExpense(ctx, tx, expense, &id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO expense_receipts (id, expense_id, tenant_id, file_name, file_size, mime_type, uploaded_by, content)
				SELECT $1, $2, i.tenant_id, i.file_name, octet_length(i.content), i.mime_type, $3, i.content FROM incoming_invoices i WHERE i.id = $4 AND i.tenant_id = $5`,
				uuid.New(), expense.ID, expense.CreatedBy, id, tenantID); err != nil {
				return err
			}
		}
		return nil
	})
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return err
	}
	return incomingError("adopt", err)
}

func (r *IncomingRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM incoming_invoices i WHERE i.id = $1 AND i.tenant_id = $2
		AND NOT EXISTS (SELECT 1 FROM expenses e WHERE e.incoming_invoice_id = i.id)`, id, tenantID)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.Conflict("Zu dieser Rechnung gibt es Ausgaben. Auch bei stornierten Ausgaben bleibt das Original erhalten.")
	}
	return incomingError("delete", err)
}
