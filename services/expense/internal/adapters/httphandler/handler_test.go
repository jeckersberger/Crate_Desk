package httphandler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// ---------------------------------------------------------------------------
// Test harness
// ---------------------------------------------------------------------------

type expenseHarness struct {
	router      http.Handler
	catRepo     *mockCategoryRepo
	expRepo     *mockExpenseRepo
	receiptRepo *mockReceiptRepo
	incoming    *fakeIncomingRepo
	reading     *fakeReading
	recurRepo   *mockRecurringRepo
	budgetRepo  *mockBudgetRepo
	userID      uuid.UUID
	tenantID    uuid.UUID
}

func newExpenseHarness() *expenseHarness {
	catRepo := &mockCategoryRepo{}
	expRepo := &mockExpenseRepo{}
	receiptRepo := &mockReceiptRepo{}
	incoming := &fakeIncomingRepo{}
	recurRepo := &mockRecurringRepo{}
	budgetRepo := &mockBudgetRepo{}
	logger := zerolog.Nop()

	catSvc := application.NewCategoryService(catRepo, logger)
	expSvc := application.NewExpenseService(expRepo, catRepo, logger)
	receiptSvc := application.NewReceiptService(receiptRepo, expRepo, logger)
	recurSvc := application.NewRecurringService(recurRepo, catRepo, logger)
	budgetSvc := application.NewBudgetService(budgetRepo, catRepo, logger)

	catHandler := httphandler.NewCategoryHandler(catSvc, logger)
	expHandler := httphandler.NewExpenseHandler(expSvc, logger)
	receiptHandler := httphandler.NewReceiptHandler(receiptSvc, logger)
	recurHandler := httphandler.NewRecurringHandler(recurSvc, logger)
	budgetHandler := httphandler.NewBudgetHandler(budgetSvc, logger)

	incomingHandler := httphandler.NewIncomingHandler(application.NewIncomingService(incoming, expSvc, logger), logger)

	reading := &fakeReading{}
	readingHandler := httphandler.NewReadingHandler(application.NewReadingService(reading.read, expRepo, reading, logger), logger)

	noop := func(next http.Handler) http.Handler { return next }
	healthFn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	router := httphandler.NewRouter(
		catHandler, expHandler, receiptHandler, incomingHandler, readingHandler, recurHandler, budgetHandler,
		healthFn, healthFn,
		testutil.TestJWTMiddleware(),
		noop, noop, noop,
	)

	uid := uuid.New()
	tid := uuid.New()
	return &expenseHarness{
		router:      router,
		catRepo:     catRepo,
		expRepo:     expRepo,
		receiptRepo: receiptRepo,
		incoming:    incoming,
		reading:     reading,
		recurRepo:   recurRepo,
		budgetRepo:  budgetRepo,
		userID:      uid,
		tenantID:    tid,
	}
}

func (h *expenseHarness) doRequest(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// ---------------------------------------------------------------------------
// Expense Categories
// ---------------------------------------------------------------------------

func TestListCategories_OK(t *testing.T) {
	h := newExpenseHarness()
	h.catRepo.listFn = func(_ context.Context, _ uuid.UUID) ([]*domain.ExpenseCategory, error) {
		return []*domain.ExpenseCategory{{ID: uuid.New(), Name: "Travel"}}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expense-categories", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Travel")
}

func TestGetCategory_OK(t *testing.T) {
	h := newExpenseHarness()

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expense-categories/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
}

func TestGetCategory_NotFound(t *testing.T) {
	h := newExpenseHarness()
	h.catRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.ExpenseCategory, error) {
		return nil, fmt.Errorf("expense category not found")
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expense-categories/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

func TestCreateCategory_OK(t *testing.T) {
	h := newExpenseHarness()
	body := map[string]interface{}{"name": "Equipment", "code": "EQ"}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/expense-categories", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusCreated)
}

func TestCreateCategory_MissingName(t *testing.T) {
	h := newExpenseHarness()
	body := map[string]interface{}{"code": "EQ"}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/expense-categories", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusBadRequest)
}

// ---------------------------------------------------------------------------
// Expenses
// ---------------------------------------------------------------------------

func TestListExpenses_OK(t *testing.T) {
	h := newExpenseHarness()
	h.expRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.ExpenseFilter) ([]*domain.Expense, int64, error) {
		return []*domain.Expense{{ID: uuid.New(), Description: "Hotel"}}, 1, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expenses", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Hotel")
}

func TestListExpenses_Unauthorized(t *testing.T) {
	h := newExpenseHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expenses", nil)
	w := h.doRequest(req)
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}

func TestGetExpense_OK(t *testing.T) {
	h := newExpenseHarness()

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expenses/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
}

func TestGetExpense_NotFound(t *testing.T) {
	h := newExpenseHarness()
	h.expRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.Expense, error) {
		return nil, fmt.Errorf("expense not found")
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expenses/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

func TestCreateExpense_OK(t *testing.T) {
	h := newExpenseHarness()
	body := map[string]interface{}{
		"description": "Taxi",
		"amount":      2500,
		"currency":    "EUR",
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/expenses", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusCreated)
}

func TestApproveExpense_OK(t *testing.T) {
	h := newExpenseHarness()

	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/expenses/"+uuid.New().String()+"/approve", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
}

func TestApproveExpense_AlreadyApproved(t *testing.T) {
	h := newExpenseHarness()
	h.expRepo.getByIDFn = func(_ context.Context, id, tid uuid.UUID) (*domain.Expense, error) {
		return &domain.Expense{ID: id, TenantID: tid, Status: domain.StatusApproved}, nil
	}

	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/expenses/"+uuid.New().String()+"/approve", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusConflict)
}

// ---------------------------------------------------------------------------
// Receipts
// ---------------------------------------------------------------------------

func TestListReceipts_OK(t *testing.T) {
	h := newExpenseHarness()
	h.receiptRepo.listByExpenseFn = func(_ context.Context, _, _ uuid.UUID) ([]*domain.ExpenseReceipt, error) {
		return []*domain.ExpenseReceipt{{ID: uuid.New(), FileName: "receipt.pdf"}}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expenses/"+uuid.New().String()+"/receipts", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "receipt.pdf")
}

// ---------------------------------------------------------------------------
// Recurring Expenses
// ---------------------------------------------------------------------------

func TestListRecurring_OK(t *testing.T) {
	h := newExpenseHarness()
	h.recurRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.RecurringExpenseFilter) ([]*domain.RecurringExpense, int64, error) {
		return []*domain.RecurringExpense{{ID: uuid.New(), Name: "Monthly Rent"}}, 1, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expenses/recurring", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Monthly Rent")
}

func TestCreateRecurring_OK(t *testing.T) {
	h := newExpenseHarness()
	body := map[string]interface{}{
		"name":      "Insurance",
		"amount":    15000,
		"frequency": "monthly",
		"next_date": domain.Today(),
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/expenses/recurring", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusCreated)
}

// ---------------------------------------------------------------------------
// Budgets
// ---------------------------------------------------------------------------

func TestListBudgets_OK(t *testing.T) {
	h := newExpenseHarness()
	h.budgetRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.BudgetFilter) ([]*domain.Budget, int64, error) {
		return []*domain.Budget{{ID: uuid.New(), Name: "Monthly Budget"}}, 1, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/expenses/budgets", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Monthly Budget")
}

func TestCreateBudget_OK(t *testing.T) {
	h := newExpenseHarness()
	body := map[string]interface{}{
		"name":        "Q1 Equipment",
		"scope_type":  "category",
		"scope_id":    uuid.NewString(),
		"period_type": "quarterly",
		"amount":      50000,
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/expenses/budgets", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusCreated)
}

func TestRecurringRejectsBadInput(t *testing.T) {
	for name, change := range map[string]map[string]any{
		"ohne Namen": {"name": " "}, "ohne Betrag": {"amount": 0}, "unbekannter Abstand": {"frequency": "daily"}, "ohne Termin": {"next_date": ""},
		"kein Datum": {"next_date": "2026-02-30"}, "Termin zu alt": {"next_date": "2001-01-01"}, "Steuersatz": {"vat_rate": 9900}, "Zahlungsart": {"payment_method": "muscheln"},
	} {
		h := newExpenseHarness()
		body := map[string]any{"name": "Miete", "amount": 100, "frequency": "monthly", "next_date": domain.Today()}
		for key, value := range change {
			body[key] = value
		}
		req := testutil.WithAuth(testutil.NewJSONRequest(http.MethodPost, "/api/v1/expenses/recurring", body), h.userID, h.tenantID, "a@t.de", "admin")
		if w := h.doRequest(req); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestCategoryBudgetNeedsCategory(t *testing.T) {
	h := newExpenseHarness()
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/expenses/budgets", map[string]any{"name": "Miete", "scope_type": "category", "amount": 100})
	if w := h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")); w.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
