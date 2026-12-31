package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

const recurringColumns = `id, tenant_id, name, category_id, amount, vat_rate, vendor, payment_method, frequency, next_date, anchor_day, is_active, created_at`

type RecurringRepo struct {
	pool *pgxpool.Pool
}

func NewRecurringRepo(pool *pgxpool.Pool) *RecurringRepo {
	return &RecurringRepo{pool: pool}
}

func scanRecurring(row pgx.Row) (*domain.RecurringExpense, error) {
	rec, next := &domain.RecurringExpense{}, time.Time{}
	err := row.Scan(&rec.ID, &rec.TenantID, &rec.Name, &rec.CategoryID, &rec.Amount, &rec.VATRate, &rec.Vendor, &rec.PaymentMethod,
		&rec.Frequency, &next, &rec.AnchorDay, &rec.IsActive, &rec.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("recurring_repo: %w", err)
	}
	rec.NextDate = next.Format("2006-01-02")
	return rec, nil
}

func (r *RecurringRepo) Create(ctx context.Context, rec *domain.RecurringExpense) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO recurring_expenses (id, tenant_id, name, category_id, amount, vat_rate, vendor, payment_method, frequency, next_date, anchor_day, is_active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING created_at`,
		rec.ID, rec.TenantID, rec.Name, rec.CategoryID, rec.Amount, rec.VATRate, rec.Vendor, rec.PaymentMethod, rec.Frequency, rec.NextDate, rec.AnchorDay, rec.IsActive,
	).Scan(&rec.CreatedAt)
	if err != nil {
		return fmt.Errorf("recurring_repo: create: %w", err)
	}
	return nil
}

func (r *RecurringRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.RecurringExpense, error) {
	return scanRecurring(r.pool.QueryRow(ctx, `SELECT `+recurringColumns+` FROM recurring_expenses WHERE id=$1 AND tenant_id=$2`, id, tenantID))
}

func (r *RecurringRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.RecurringExpenseFilter) ([]*domain.RecurringExpense, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM recurring_expenses WHERE tenant_id=$1`, tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("recurring_repo: count: %w", err)
	}
	page, perPage := max(filter.Page, 1), filter.PerPage
	if perPage < 1 {
		perPage = 20
	}
	rows, err := r.pool.Query(ctx, `SELECT `+recurringColumns+` FROM recurring_expenses WHERE tenant_id=$1 ORDER BY is_active DESC, next_date, name, id LIMIT $2 OFFSET $3`, tenantID, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, fmt.Errorf("recurring_repo: list: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.RecurringExpense, error) { return scanRecurring(row) })
	return items, total, err
}

// Change ändert eine Vorlage unter Sperre, damit ein gleichzeitiger Lauf keinen Termin zurücksetzt.
func (r *RecurringRepo) Change(ctx context.Context, id, tenantID uuid.UUID, fn func(*domain.RecurringExpense) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		rec, err := scanRecurring(tx.QueryRow(ctx, `SELECT `+recurringColumns+` FROM recurring_expenses WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenantID))
		if err != nil {
			return err
		}
		if err := fn(rec); err != nil {
			return err
		}
		return saveRecurring(ctx, tx, rec)
	})
}

func saveRecurring(ctx context.Context, tx pgx.Tx, rec *domain.RecurringExpense) error {
	_, err := tx.Exec(ctx, `
		UPDATE recurring_expenses SET name=$3, category_id=$4, amount=$5, vat_rate=$6, vendor=$7, payment_method=$8, frequency=$9, next_date=$10, anchor_day=$11, is_active=$12
		WHERE id=$1 AND tenant_id=$2`,
		rec.ID, rec.TenantID, rec.Name, rec.CategoryID, rec.Amount, rec.VATRate, rec.Vendor, rec.PaymentMethod, rec.Frequency, rec.NextDate, rec.AnchorDay, rec.IsActive)
	if err != nil {
		return fmt.Errorf("recurring_repo: update: %w", err)
	}
	return nil
}

func (r *RecurringRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM recurring_expenses WHERE id=$1 AND tenant_id=$2`, id, tenantID)
	if err != nil {
		return fmt.Errorf("recurring_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// ListDue nennt die fälligen Vorlagen aller Firmen; der Lauf kennt keinen angemeldeten Benutzer.
func (r *RecurringRepo) ListDue(ctx context.Context, today string) ([]*domain.RecurringExpense, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+recurringColumns+` FROM recurring_expenses WHERE is_active AND next_date <= $1::date ORDER BY next_date, id`, today)
	if err != nil {
		return nil, fmt.Errorf("recurring_repo: due: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.RecurringExpense, error) { return scanRecurring(row) })
}

// BookDue legt alle fälligen Ausgaben einer Vorlage an und rückt den Termin im selben Schritt
// weiter. Die Sperre und der eindeutige Index verhindern doppelte Ausgaben.
func (r *RecurringRepo) BookDue(ctx context.Context, id, tenantID uuid.UUID, today string) (created int, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		created = 0
		rec, err := scanRecurring(tx.QueryRow(ctx, `SELECT `+recurringColumns+` FROM recurring_expenses WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenantID))
		if errors.Is(err, apperrors.ErrNotFound) {
			return nil // gerade gelöscht
		}
		if err != nil {
			return err
		}
		due, err := rec.TakeDue(today)
		if err != nil {
			return err
		}
		for _, expense := range due {
			var known bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM expenses WHERE recurring_id=$1 AND tenant_id=$2 AND recurring_date=$3)`, id, tenantID, expense.ExpenseDate).Scan(&known); err != nil {
				return fmt.Errorf("recurring_repo: book: %w", err)
			}
			if known {
				continue // Der Termin wurde zurückgestellt, die Ausgabe gibt es schon.
			}
			if err := insertExpense(ctx, tx, expense, nil); err != nil {
				return err
			}
			created++
		}
		return saveRecurring(ctx, tx, rec)
	})
	return created, err
}

var _ domain.RecurringExpenseRepository = (*RecurringRepo)(nil)
