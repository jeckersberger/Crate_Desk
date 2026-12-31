package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// LastFromVendor liefert die jüngste geprüfte Ausgabe des Lieferanten oder nil. IBAN
// und USt-IdNr. sind eindeutiger als der Name und gehen deshalb vor.
func (r *ExpenseRepo) LastFromVendor(ctx context.Context, tenantID uuid.UUID, iban, vatID, name string) (*domain.Expense, error) {
	e, err := scanExpense(r.pool.QueryRow(ctx, `SELECT `+expenseColumns+` FROM expenses e
		WHERE e.tenant_id = $1 AND e.vendor <> '' AND e.status IN ('pending','approved') AND NOT ('vendor' = ANY(e.review_fields))
		  AND (($2 <> '' AND e.vendor_iban = $2) OR ($3 <> '' AND e.vendor_vat_id = $3) OR ($4 <> '' AND lower(e.vendor) = lower($4)))
		ORDER BY ($2 <> '' AND e.vendor_iban IS NOT DISTINCT FROM $2) DESC, ($3 <> '' AND e.vendor_vat_id IS NOT DISTINCT FROM $3) DESC, e.expense_date DESC, e.created_at DESC
		LIMIT 1`, tenantID, iban, vatID, strings.TrimSpace(name)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("expense_repo: vendor: %w", err)
	}
	return e, nil
}
