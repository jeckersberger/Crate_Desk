package domain

import (
	"context"

	"github.com/google/uuid"
)

type ExpenseCategoryRepository interface {
	Create(ctx context.Context, category *ExpenseCategory) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*ExpenseCategory, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*ExpenseCategory, error)
	Update(ctx context.Context, category *ExpenseCategory) error
}

type ExpenseRepository interface {
	Create(ctx context.Context, expense *Expense) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Expense, error)
	List(ctx context.Context, tenantID uuid.UUID, filter ExpenseFilter) ([]*Expense, int64, error)
	Summary(ctx context.Context, tenantID uuid.UUID, filter ExpenseFilter) (*ExpenseSummary, error)
	// TaxYear liefert die im Jahr bezahlten und die dafür noch ungeklärten Belege.
	TaxYear(ctx context.Context, tenantID uuid.UUID, year int) (*TaxYear, error)
	// Update speichert nur, solange der Beleg seit dem Lesen unverändert ist und den Status previous hat.
	Update(ctx context.Context, expense *Expense, previous string) error
	// Delete entfernt den Beleg samt Dateien, solange er nicht festgeschrieben ist.
	Delete(ctx context.Context, id, tenantID uuid.UUID) error
}

// VendorHistory findet frühere Ausgaben eines Lieferanten.
type VendorHistory interface {
	// LastFromVendor liefert nil, wenn der Lieferant noch unbekannt ist.
	LastFromVendor(ctx context.Context, tenantID uuid.UUID, iban, vatID, name string) (*Expense, error)
}

type ExpenseReceiptRepository interface {
	Create(ctx context.Context, receipt *ExpenseReceipt) error
	ListByExpense(ctx context.Context, expenseID uuid.UUID, tenantID uuid.UUID) ([]*ExpenseReceipt, error)
	GetContent(ctx context.Context, id, expenseID, tenantID uuid.UUID) (*ExpenseReceipt, error)
	Delete(ctx context.Context, id, expenseID, tenantID uuid.UUID) error
}

// RecurringExpenseRepository defines persistence operations for RecurringExpense aggregates.
type RecurringExpenseRepository interface {
	Create(ctx context.Context, rec *RecurringExpense) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*RecurringExpense, error)
	List(ctx context.Context, tenantID uuid.UUID, filter RecurringExpenseFilter) ([]*RecurringExpense, int64, error)
	// Change liest, ändert und speichert eine Vorlage unter Sperre.
	Change(ctx context.Context, id, tenantID uuid.UUID, fn func(*RecurringExpense) error) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	// ListDue nennt die aktiven Vorlagen aller Firmen, deren Termin erreicht ist.
	ListDue(ctx context.Context, today string) ([]*RecurringExpense, error)
	// BookDue legt die fälligen Ausgaben einer Vorlage genau einmal an und liefert deren Anzahl.
	BookDue(ctx context.Context, id, tenantID uuid.UUID, today string) (int, error)
}

// BudgetRepository defines persistence operations for Budget aggregates.
type BudgetRepository interface {
	Create(ctx context.Context, budget *Budget) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Budget, error)
	List(ctx context.Context, tenantID uuid.UUID, filter BudgetFilter) ([]*Budget, int64, error)
	Update(ctx context.Context, budget *Budget) error
}
