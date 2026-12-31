package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock: ExpenseCategoryRepository
// ---------------------------------------------------------------------------

type mockCategoryRepo struct {
	createFn  func(ctx context.Context, cat *domain.ExpenseCategory) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.ExpenseCategory, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID) ([]*domain.ExpenseCategory, error)
	updateFn  func(ctx context.Context, cat *domain.ExpenseCategory) error
}

func (m *mockCategoryRepo) Create(ctx context.Context, cat *domain.ExpenseCategory) error {
	if m.createFn != nil {
		return m.createFn(ctx, cat)
	}
	return nil
}

func (m *mockCategoryRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.ExpenseCategory, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ExpenseCategory{ID: id, TenantID: tenantID, Name: "Travel"}, nil
}

func (m *mockCategoryRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.ExpenseCategory, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return []*domain.ExpenseCategory{}, nil
}

func (m *mockCategoryRepo) Update(ctx context.Context, cat *domain.ExpenseCategory) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, cat)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Mock: ExpenseRepository
// ---------------------------------------------------------------------------

type mockExpenseRepo struct {
	createFn  func(ctx context.Context, exp *domain.Expense) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Expense, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, filter domain.ExpenseFilter) ([]*domain.Expense, int64, error)
	updateFn  func(ctx context.Context, exp *domain.Expense) error
}

func (m *mockExpenseRepo) Create(ctx context.Context, exp *domain.Expense) error {
	if m.createFn != nil {
		return m.createFn(ctx, exp)
	}
	return nil
}

func (m *mockExpenseRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Expense, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Expense{ID: id, TenantID: tenantID, Description: "Test expense", Status: domain.StatusPending}, nil
}

func (m *mockExpenseRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.ExpenseFilter) ([]*domain.Expense, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return []*domain.Expense{}, 0, nil
}

func (m *mockExpenseRepo) Update(ctx context.Context, exp *domain.Expense, _ string) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, exp)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Mock: ExpenseReceiptRepository
// ---------------------------------------------------------------------------

func (m *mockExpenseRepo) Summary(context.Context, uuid.UUID, domain.ExpenseFilter) (*domain.ExpenseSummary, error) {
	return &domain.ExpenseSummary{}, nil
}

func (m *mockExpenseRepo) TaxYear(_ context.Context, _ uuid.UUID, year int) (*domain.TaxYear, error) {
	return &domain.TaxYear{Year: year, Paid: []*domain.Expense{}, Open: []*domain.Expense{}}, nil
}

func (m *mockExpenseRepo) Delete(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (m *mockReceiptRepo) GetContent(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*domain.ExpenseReceipt, error) {
	return m.content, m.contentErr
}

func (m *mockReceiptRepo) Delete(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error { return nil }

type mockReceiptRepo struct {
	content         *domain.ExpenseReceipt
	contentErr      error
	createFn        func(ctx context.Context, receipt *domain.ExpenseReceipt) error
	listByExpenseFn func(ctx context.Context, expenseID, tenantID uuid.UUID) ([]*domain.ExpenseReceipt, error)
}

func (m *mockReceiptRepo) Create(ctx context.Context, receipt *domain.ExpenseReceipt) error {
	if m.createFn != nil {
		return m.createFn(ctx, receipt)
	}
	return nil
}

func (m *mockReceiptRepo) ListByExpense(ctx context.Context, expenseID, tenantID uuid.UUID) ([]*domain.ExpenseReceipt, error) {
	if m.listByExpenseFn != nil {
		return m.listByExpenseFn(ctx, expenseID, tenantID)
	}
	return []*domain.ExpenseReceipt{}, nil
}

// ---------------------------------------------------------------------------
// Mock: RecurringExpenseRepository
// ---------------------------------------------------------------------------

type mockRecurringRepo struct {
	createFn  func(ctx context.Context, rec *domain.RecurringExpense) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.RecurringExpense, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, filter domain.RecurringExpenseFilter) ([]*domain.RecurringExpense, int64, error)
	deleteFn  func(ctx context.Context, id, tenantID uuid.UUID) error
	due       []*domain.RecurringExpense
	booked    []uuid.UUID
	bookErr   map[uuid.UUID]error
}

func (m *mockRecurringRepo) Create(ctx context.Context, rec *domain.RecurringExpense) error {
	if m.createFn != nil {
		return m.createFn(ctx, rec)
	}
	return nil
}

func (m *mockRecurringRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.RecurringExpense, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.RecurringExpense{ID: id, TenantID: tenantID, Name: "Monthly Rent"}, nil
}

func (m *mockRecurringRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.RecurringExpenseFilter) ([]*domain.RecurringExpense, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return []*domain.RecurringExpense{}, 0, nil
}

func (m *mockRecurringRepo) Change(ctx context.Context, id, tenantID uuid.UUID, fn func(*domain.RecurringExpense) error) error {
	rec, err := m.GetByID(ctx, id, tenantID)
	if err != nil {
		return err
	}
	return fn(rec)
}
func (m *mockRecurringRepo) ListDue(context.Context, string) ([]*domain.RecurringExpense, error) {
	return m.due, nil
}
func (m *mockRecurringRepo) BookDue(_ context.Context, id, _ uuid.UUID, _ string) (int, error) {
	m.booked = append(m.booked, id)
	return 1, m.bookErr[id]
}

func (m *mockRecurringRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Mock: BudgetRepository
// ---------------------------------------------------------------------------

type mockBudgetRepo struct {
	createFn  func(ctx context.Context, budget *domain.Budget) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Budget, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, filter domain.BudgetFilter) ([]*domain.Budget, int64, error)
	updateFn  func(ctx context.Context, budget *domain.Budget) error
}

func (m *mockBudgetRepo) Create(ctx context.Context, budget *domain.Budget) error {
	if m.createFn != nil {
		return m.createFn(ctx, budget)
	}
	return nil
}

func (m *mockBudgetRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Budget, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Budget{ID: id, TenantID: tenantID, Name: "Monthly Budget"}, nil
}

func (m *mockBudgetRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.BudgetFilter) ([]*domain.Budget, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return []*domain.Budget{}, 0, nil
}

func (m *mockBudgetRepo) Update(ctx context.Context, budget *domain.Budget) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, budget)
	}
	return nil
}
