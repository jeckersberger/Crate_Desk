package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ---------------------------------------------------------------------------
// Test Harness
// ---------------------------------------------------------------------------

type testHarness struct {
	router       *chi.Mux
	customerRepo *mockCustomerRepo
	contactRepo  *mockContactRepo
	noteRepo     *mockContactNoteRepo
	tenantID     uuid.UUID
	userID       uuid.UUID
}

func newTestHarness() *testHarness {
	logger := zerolog.New(os.Stderr).Level(zerolog.Disabled)

	customerRepo := newMockCustomerRepo()
	contactRepo := newMockContactRepo()
	noteRepo := newMockContactNoteRepo()

	customerService := application.NewCustomerService(customerRepo, logger)
	contactService := application.NewContactService(contactRepo, noteRepo, logger)

	customerHandler := httphandler.NewCustomerHandler(customerService, logger)
	contactHandler := httphandler.NewContactHandler(contactService, logger)

	healthHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	})
	noopMiddleware := func(next http.Handler) http.Handler { return next }

	router := httphandler.NewRouter(
		customerHandler,
		contactHandler,
		healthHandler,
		healthHandler,
		testutil.TestJWTMiddleware(),
		noopMiddleware,
		noopMiddleware,
		noopMiddleware,
	)

	tenantID := uuid.New()
	userID := uuid.New()

	return &testHarness{
		router:       router,
		customerRepo: customerRepo,
		contactRepo:  contactRepo,
		noteRepo:     noteRepo,
		tenantID:     tenantID,
		userID:       userID,
	}
}

func (h *testHarness) adminToken() string {
	return testutil.MakeTestToken(h.userID, h.tenantID, "admin@test.de", "admin")
}

func (h *testHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func (h *testHarness) seedCustomer(name string) *domain.Customer {
	c := &domain.Customer{
		ID:          uuid.New(),
		TenantID:    h.tenantID,
		CompanyName: name,
		Email:       "info@" + name + ".de",
		IsActive:    true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	h.customerRepo.customers[c.ID] = c
	return c
}

func (h *testHarness) seedContact(customerID uuid.UUID) *domain.Contact {
	c := &domain.Contact{
		ID:         uuid.New(),
		TenantID:   h.tenantID,
		CustomerID: customerID,
		FirstName:  "Max",
		LastName:   "Mustermann",
		Email:      "max@test.de",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	h.contactRepo.contacts[c.ID] = c
	return c
}

func (h *testHarness) seedNote(contactID uuid.UUID) *domain.ContactNote {
	n := &domain.ContactNote{
		ID:        uuid.New(),
		TenantID:  h.tenantID,
		ContactID: contactID,
		Content:   "Test note content",
		CreatedBy: &h.userID,
		CreatedAt: time.Now(),
	}
	h.noteRepo.notes[n.ID] = n
	return n
}

// ===========================================================================
// Customer endpoint tests
// ===========================================================================

func TestCustomer_List_Success(t *testing.T) {
	h := newTestHarness()
	h.seedCustomer("ACME")

	req := testutil.NewJSONRequest("GET", "/api/v1/customers", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "ACME")
}

func TestCustomer_List_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/customers", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestCustomer_Get_Success(t *testing.T) {
	h := newTestHarness()
	c := h.seedCustomer("ACME")

	req := testutil.NewJSONRequest("GET", "/api/v1/customers/"+c.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "ACME")
}

func TestCustomer_Get_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/customers/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestCustomer_Get_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/customers/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCustomer_Create_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/customers", map[string]any{
		"company_name": "NewCo",
		"email":        "info@newco.de",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "NewCo")
}

func TestCustomer_Create_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/customers", map[string]any{
		"email": "info@newco.de",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCustomer_Create_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/customers", map[string]any{
		"company_name": "NewCo",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestCustomer_Update_Success(t *testing.T) {
	h := newTestHarness()
	c := h.seedCustomer("OldName")

	req := testutil.NewJSONRequest("PUT", "/api/v1/customers/"+c.ID.String(), map[string]any{
		"company_name": "NewName",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "NewName")
}

func TestCustomer_Update_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/customers/"+uuid.New().String(), map[string]any{
		"company_name": "NewName",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestCustomer_Delete_Success(t *testing.T) {
	h := newTestHarness()
	c := h.seedCustomer("ToDelete")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/customers/"+c.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestCustomer_Delete_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/customers/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestCustomer_Search_Success(t *testing.T) {
	h := newTestHarness()
	h.seedCustomer("Searchable")

	req := testutil.NewJSONRequest("GET", "/api/v1/customers/search?q=Search", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestCustomer_Search_MissingQuery(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/customers/search", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ===========================================================================
// Contact endpoint tests
// ===========================================================================

func TestContact_ListByCustomer_Success(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")
	h.seedContact(cust.ID)

	req := testutil.NewJSONRequest("GET", "/api/v1/customers/"+cust.ID.String()+"/contacts", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Mustermann")
}

func TestContact_Get_Success(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")
	contact := h.seedContact(cust.ID)

	req := testutil.NewJSONRequest("GET", "/api/v1/contacts/"+contact.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Mustermann")
}

func TestContact_Get_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/contacts/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestContact_Create_Success(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")

	req := testutil.NewJSONRequest("POST", "/api/v1/contacts", map[string]any{
		"customer_id": cust.ID.String(),
		"first_name":  "Anna",
		"last_name":   "Schmidt",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Schmidt")
}

func TestContact_Create_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/contacts", map[string]any{
		"customer_id": uuid.New().String(),
		"first_name":  "Anna",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestContact_Update_Success(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")
	contact := h.seedContact(cust.ID)

	req := testutil.NewJSONRequest("PUT", "/api/v1/contacts/"+contact.ID.String(), map[string]any{
		"first_name": "Updated",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Updated")
}

func TestContact_Delete_Success(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")
	contact := h.seedContact(cust.ID)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/contacts/"+contact.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestContact_Delete_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/contacts/"+uuid.New().String(), nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ===========================================================================
// Contact Note endpoint tests
// ===========================================================================

func TestContactNote_AddNote_Success(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")
	contact := h.seedContact(cust.ID)

	req := testutil.NewJSONRequest("POST", "/api/v1/contacts/"+contact.ID.String()+"/notes", map[string]any{
		"content": "Important note",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Important note")
}

func TestContactNote_AddNote_EmptyContent(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")
	contact := h.seedContact(cust.ID)

	req := testutil.NewJSONRequest("POST", "/api/v1/contacts/"+contact.ID.String()+"/notes", map[string]any{
		"content": "",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestContactNote_ListNotes_Success(t *testing.T) {
	h := newTestHarness()
	cust := h.seedCustomer("ACME")
	contact := h.seedContact(cust.ID)
	h.seedNote(contact.ID)

	req := testutil.NewJSONRequest("GET", "/api/v1/contacts/"+contact.ID.String()+"/notes", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Test note content")
}

// ===========================================================================
// Health endpoint
// ===========================================================================

func TestHealth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/health", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}
