package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

const receiptColumns = `id, expense_id, tenant_id, file_name, COALESCE(file_size,0), COALESCE(mime_type,''), content IS NOT NULL, uploaded_by, created_at`

type ReceiptRepo struct {
	pool *pgxpool.Pool
}

func NewReceiptRepo(pool *pgxpool.Pool) *ReceiptRepo {
	return &ReceiptRepo{pool: pool}
}

func receiptFields(r *domain.ExpenseReceipt) []any {
	return []any{&r.ID, &r.ExpenseID, &r.TenantID, &r.FileName, &r.FileSize, &r.MimeType, &r.Available, &r.UploadedBy, &r.CreatedAt}
}

func (r *ReceiptRepo) Create(ctx context.Context, receipt *domain.ExpenseReceipt) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO expense_receipts (id, expense_id, tenant_id, file_name, file_size, mime_type, uploaded_by, content)
		SELECT $1, e.id, e.tenant_id, $4, $5, $6, $7, $8 FROM expenses e WHERE e.id = $2 AND e.tenant_id = $3
		RETURNING created_at`,
		receipt.ID, receipt.ExpenseID, receipt.TenantID, receipt.FileName, receipt.FileSize, receipt.MimeType, receipt.UploadedBy, receipt.Content,
	).Scan(&receipt.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("receipt_repo: create: %w", err)
	}
	return nil
}

func (r *ReceiptRepo) ListByExpense(ctx context.Context, expenseID uuid.UUID, tenantID uuid.UUID) ([]*domain.ExpenseReceipt, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+receiptColumns+` FROM expense_receipts WHERE expense_id = $1 AND tenant_id = $2 ORDER BY created_at, id`, expenseID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("receipt_repo: list: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.ExpenseReceipt, error) {
		receipt := &domain.ExpenseReceipt{}
		return receipt, row.Scan(receiptFields(receipt)...)
	})
	if err != nil {
		return nil, fmt.Errorf("receipt_repo: list: %w", err)
	}
	return items, nil
}

func (r *ReceiptRepo) GetContent(ctx context.Context, id, expenseID, tenantID uuid.UUID) (*domain.ExpenseReceipt, error) {
	receipt := &domain.ExpenseReceipt{}
	err := r.pool.QueryRow(ctx, `SELECT `+receiptColumns+`, content FROM expense_receipts
		WHERE id = $1 AND expense_id = $2 AND tenant_id = $3 AND content IS NOT NULL`, id, expenseID, tenantID,
	).Scan(append(receiptFields(receipt), &receipt.Content)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("receipt_repo: content: %w", err)
	}
	return receipt, nil
}

func (r *ReceiptRepo) Delete(ctx context.Context, id, expenseID, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM expense_receipts r USING expenses e
		WHERE r.id = $1 AND r.expense_id = $2 AND r.tenant_id = $3
		  AND e.id = r.expense_id AND e.tenant_id = r.tenant_id AND e.status NOT IN ('approved','cancelled')`, id, expenseID, tenantID)
	if err != nil {
		return fmt.Errorf("receipt_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}
