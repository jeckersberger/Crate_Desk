package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockCategoryRepo struct {
	createFn  func(ctx context.Context, c *domain.ExpenseCategory) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ExpenseCategory, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID) ([]*domain.ExpenseCategory, error)
	updateFn  func(ctx context.Context, c *domain.ExpenseCategory) error
}

func (m *mockCategoryRepo) Create(ctx context.Context, c *domain.ExpenseCategory) error {
	if m.createFn != nil {
		return m.createFn(ctx, c)
	}
	return nil
}
func (m *mockCategoryRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ExpenseCategory, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ExpenseCategory{ID: id, TenantID: tenantID, Name: "Travel"}, nil
}
func (m *mockCategoryRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.ExpenseCategory, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}
func (m *mockCategoryRepo) Update(ctx context.Context, c *domain.ExpenseCategory) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, c)
	}
	return nil
}

type mockExpenseRepo struct {
	createFn  func(ctx context.Context, e *domain.Expense) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Expense, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.ExpenseFilter) ([]*domain.Expense, int64, error)
	updateFn  func(ctx context.Context, e *domain.Expense) error
}

func (m *mockExpenseRepo) TaxYear(context.Context, uuid.UUID, int) (*domain.TaxYear, error) {
	return &domain.TaxYear{}, nil
}

func (m *mockExpenseRepo) Create(ctx context.Context, e *domain.Expense) error {
	if m.createFn != nil {
		return m.createFn(ctx, e)
	}
	return nil
}
func (m *mockExpenseRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Expense, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Expense{ID: id, TenantID: tenantID, Description: "Test", Status: domain.StatusPending}, nil
}
func (m *mockExpenseRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.ExpenseFilter) ([]*domain.Expense, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockExpenseRepo) Update(ctx context.Context, e *domain.Expense, _ string) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, e)
	}
	return nil
}

func (m *mockExpenseRepo) Summary(context.Context, uuid.UUID, domain.ExpenseFilter) (*domain.ExpenseSummary, error) {
	return &domain.ExpenseSummary{}, nil
}

func (m *mockExpenseRepo) Delete(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (m *mockReceiptRepo) GetContent(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*domain.ExpenseReceipt, error) {
	return m.content, m.contentErr
}

func (m *mockReceiptRepo) Delete(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error { return nil }

type mockReceiptRepo struct {
	content         *domain.ExpenseReceipt
	contentErr      error
	createFn        func(ctx context.Context, r *domain.ExpenseReceipt) error
	listByExpenseFn func(ctx context.Context, expenseID uuid.UUID, tenantID uuid.UUID) ([]*domain.ExpenseReceipt, error)
}

func (m *mockReceiptRepo) Create(ctx context.Context, r *domain.ExpenseReceipt) error {
	if m.createFn != nil {
		return m.createFn(ctx, r)
	}
	return nil
}
func (m *mockReceiptRepo) ListByExpense(ctx context.Context, expenseID uuid.UUID, tenantID uuid.UUID) ([]*domain.ExpenseReceipt, error) {
	if m.listByExpenseFn != nil {
		return m.listByExpenseFn(ctx, expenseID, tenantID)
	}
	return nil, nil
}

type mockRecurringRepo struct {
	createFn  func(ctx context.Context, r *domain.RecurringExpense) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.RecurringExpense, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.RecurringExpenseFilter) ([]*domain.RecurringExpense, int64, error)
	deleteFn  func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	due       []*domain.RecurringExpense
	booked    []uuid.UUID
	bookErr   map[uuid.UUID]error
}

func (m *mockRecurringRepo) Create(ctx context.Context, r *domain.RecurringExpense) error {
	if m.createFn != nil {
		return m.createFn(ctx, r)
	}
	return nil
}
func (m *mockRecurringRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.RecurringExpense, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.RecurringExpense{ID: id, TenantID: tenantID, Name: "Rent"}, nil
}
func (m *mockRecurringRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.RecurringExpenseFilter) ([]*domain.RecurringExpense, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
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
func (m *mockRecurringRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

type mockBudgetRepo struct {
	createFn  func(ctx context.Context, b *domain.Budget) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Budget, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.BudgetFilter) ([]*domain.Budget, int64, error)
	updateFn  func(ctx context.Context, b *domain.Budget) error
}

func (m *mockBudgetRepo) Create(ctx context.Context, b *domain.Budget) error {
	if m.createFn != nil {
		return m.createFn(ctx, b)
	}
	return nil
}
func (m *mockBudgetRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Budget, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Budget{ID: id, TenantID: tenantID, Name: "Q4"}, nil
}
func (m *mockBudgetRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.BudgetFilter) ([]*domain.Budget, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockBudgetRepo) Update(ctx context.Context, b *domain.Budget) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, b)
	}
	return nil
}

func ptr[T any](value T) *T { return &value }

var (
	expTenantID = uuid.New()
	expUserID   = uuid.New()
	expCtx      = context.Background()
)

// ---------------------------------------------------------------------------
// CategoryService tests
// ---------------------------------------------------------------------------

func TestCategoryService_Create_Success(t *testing.T) {
	svc := NewCategoryService(&mockCategoryRepo{}, zerolog.Nop())
	c, err := svc.Create(expCtx, expTenantID, CreateCategoryRequest{Name: "Travel"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if c.Name != "Travel" {
		t.Errorf("expected name 'Travel', got %q", c.Name)
	}
}

func TestCategoryService_Create_EmptyName(t *testing.T) {
	svc := NewCategoryService(&mockCategoryRepo{}, zerolog.Nop())
	_, err := svc.Create(expCtx, expTenantID, CreateCategoryRequest{})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

// ---------------------------------------------------------------------------
// ExpenseService tests
// ---------------------------------------------------------------------------

func TestExpenseService_Create_Success(t *testing.T) {
	svc := NewExpenseService(&mockExpenseRepo{}, &mockCategoryRepo{}, zerolog.Nop())
	e, err := svc.Create(expCtx, expTenantID, expUserID, ExpenseInput{
		Description: ptr("Hotel night"),
		Amount:      ptr(int64(15000)),
		ExpenseDate: ptr("2025-06-01"),
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if e.Status != domain.StatusPending {
		t.Errorf("expected status pending, got %q", e.Status)
	}
}

func TestExpenseService_Create_MissingDescription(t *testing.T) {
	svc := NewExpenseService(&mockExpenseRepo{}, &mockCategoryRepo{}, zerolog.Nop())
	_, err := svc.Create(expCtx, expTenantID, expUserID, ExpenseInput{Amount: ptr(int64(100))})
	if err == nil {
		t.Fatal("expected error for missing description")
	}
}

func TestExpenseService_Create_RepoError(t *testing.T) {
	repo := &mockExpenseRepo{createFn: func(_ context.Context, _ *domain.Expense) error { return errors.New("db") }}
	svc := NewExpenseService(repo, &mockCategoryRepo{}, zerolog.Nop())
	_, err := svc.Create(expCtx, expTenantID, expUserID, ExpenseInput{Description: ptr("Test"), Amount: ptr(int64(100))})
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

// ---------------------------------------------------------------------------
// RecurringExpenseService tests
// ---------------------------------------------------------------------------

func TestRecurringService_Create_Success(t *testing.T) {
	svc := NewRecurringService(&mockRecurringRepo{}, &mockCategoryRepo{}, zerolog.Nop())
	r, err := svc.Create(expCtx, expTenantID, RecurringInput{Name: ptr("Rent"), Amount: ptr(int64(50000)), NextDate: ptr("2099-01-31")})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if r.Name != "Rent" {
		t.Errorf("expected name 'Rent', got %q", r.Name)
	}
}

func TestRecurringService_Create_EmptyName(t *testing.T) {
	svc := NewRecurringService(&mockRecurringRepo{}, &mockCategoryRepo{}, zerolog.Nop())
	_, err := svc.Create(expCtx, expTenantID, RecurringInput{Amount: ptr(int64(100)), NextDate: ptr("2099-01-31")})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

// ---------------------------------------------------------------------------
// BudgetService tests
// ---------------------------------------------------------------------------

func TestBudgetService_Create_Success(t *testing.T) {
	svc := NewBudgetService(&mockBudgetRepo{}, &mockCategoryRepo{}, zerolog.Nop())
	b, err := svc.Create(expCtx, expTenantID, CreateBudgetRequest{Name: "Q4 Budget", Amount: 100000})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if b.Name != "Q4 Budget" {
		t.Errorf("expected name 'Q4 Budget', got %q", b.Name)
	}
}

func TestBudgetService_Create_EmptyName(t *testing.T) {
	svc := NewBudgetService(&mockBudgetRepo{}, &mockCategoryRepo{}, zerolog.Nop())
	_, err := svc.Create(expCtx, expTenantID, CreateBudgetRequest{Amount: 100})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

// Eine fehlerhafte Vorlage darf die übrigen nicht aufhalten.
func TestRunDueContinuesAfterFailure(t *testing.T) {
	broken, fine := &domain.RecurringExpense{ID: uuid.New()}, &domain.RecurringExpense{ID: uuid.New()}
	repo := &mockRecurringRepo{due: []*domain.RecurringExpense{broken, fine}, bookErr: map[uuid.UUID]error{broken.ID: errors.New("kaputt")}}
	if created := NewRecurringService(repo, &mockCategoryRepo{}, zerolog.Nop()).RunDue(expCtx); created != 1 || len(repo.booked) != 2 {
		t.Fatalf("angelegt %d, versucht %d", created, len(repo.booked))
	}
}

// Beim Start wird sofort gebucht, mit dem Dienst endet auch der Lauf.
func TestRunBooksAtStartAndStops(t *testing.T) {
	repo := &mockRecurringRepo{due: []*domain.RecurringExpense{{ID: uuid.New()}}}
	ctx, cancel := context.WithCancel(expCtx)
	cancel()
	done := make(chan struct{})
	go func() {
		NewRecurringService(repo, &mockCategoryRepo{}, zerolog.Nop()).Run(ctx, time.Hour)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("der Lauf endet nicht")
	}
	if len(repo.booked) != 1 {
		t.Fatalf("beim Start gebucht: %d", len(repo.booked))
	}
}
