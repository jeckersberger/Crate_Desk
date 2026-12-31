package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// TaxYear ordnet Belege nach dem Zahltag zu. Unbezahlte Belege früherer Jahre
// bleiben ungeklärt, bis ihr Zahltag eingetragen ist.
func (r *ExpenseRepo) TaxYear(ctx context.Context, tenantID uuid.UUID, year int) (*domain.TaxYear, error) {
	from, to := fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-12-31", year)
	result := &domain.TaxYear{Year: year}
	for target, condition := range map[*[]*domain.Expense]string{
		&result.Paid: `e.status = 'approved' AND e.paid_date BETWEEN $2::date AND $3::date`,
		&result.Open: `(e.status = 'pending' AND e.paid_date BETWEEN $2::date AND $3::date
			OR e.status IN ('pending','approved') AND e.paid_date IS NULL AND e.expense_date <= $3::date)`,
	} {
		rows, err := r.pool.Query(ctx, `SELECT `+expenseColumns+` FROM expenses e WHERE e.tenant_id = $1 AND `+condition+`
			ORDER BY COALESCE(e.paid_date, e.expense_date), e.created_at, e.id`, tenantID, from, to)
		if err != nil {
			return nil, fmt.Errorf("expense_repo: tax year: %w", err)
		}
		if *target, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.Expense, error) { return scanExpense(row) }); err != nil {
			return nil, fmt.Errorf("expense_repo: tax year: %w", err)
		}
	}
	return result, nil
}
