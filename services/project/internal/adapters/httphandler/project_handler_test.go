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

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ---------------------------------------------------------------------------
// testHarness
// ---------------------------------------------------------------------------

type testHarness struct {
	router        *chi.Mux
	projectRepo   *mockProjectRepo
	equipmentRepo *mockProjectEquipmentRepo
	packlistRepo  *mockPacklistRepo
	reservRepo    *mockReservationRepo
	tenantID      uuid.UUID
	userID        uuid.UUID
	rentalCore    *mockRentalCore
}

func newTestHarness(cores ...httphandler.RentalCore) *testHarness {
	logger := zerolog.New(os.Stderr).Level(zerolog.Disabled)

	projectRepo := newMockProjectRepo()
	equipmentRepo := newMockProjectEquipmentRepo()
	packlistRepo := newMockPacklistRepo()
	reservRepo := newMockReservationRepo()

	projectService := application.NewProjectService(projectRepo, equipmentRepo, packlistRepo, logger)

	rentalCore := &mockRentalCore{}
	var core httphandler.RentalCore = rentalCore
	if len(cores) > 0 {
		core = cores[0]
	}
	requirementCore, _ := core.(application.RequirementCore)
	packingCore, _ := core.(application.PackingCore)
	packlistService := application.NewPacklistService(packlistRepo, projectRepo, logger, packingCore)
	reservationService := application.NewReservationService(reservRepo, projectRepo, logger, requirementCore)
	projectHandler := httphandler.NewProjectHandler(projectService, logger, core)
	packlistHandler := httphandler.NewPacklistHandler(packlistService, logger)
	reservationHandler := httphandler.NewReservationHandler(reservationService, logger)

	healthHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	})

	noopMiddleware := func(next http.Handler) http.Handler { return next }

	router := httphandler.NewRouter(
		projectHandler,
		packlistHandler,
		reservationHandler,
		healthHandler,
		healthHandler,
		testutil.TestJWTMiddleware(),
		noopMiddleware, // CORS
		noopMiddleware, // Recovery
		noopMiddleware, // RequestID
	)

	tenantID := uuid.New()
	userID := uuid.New()

	return &testHarness{
		router:        router,
		projectRepo:   projectRepo,
		equipmentRepo: equipmentRepo,
		packlistRepo:  packlistRepo,
		reservRepo:    reservRepo,
		tenantID:      tenantID,
		userID:        userID,
		rentalCore:    rentalCore,
	}
}

func (h *testHarness) adminToken() string {
	return testutil.MakeTestToken(h.userID, h.tenantID, "admin@test.de", "admin")
}

func (h *testHarness) managerToken() string {
	return testutil.MakeTestToken(h.userID, h.tenantID, "manager@test.de", "manager")
}

func (h *testHarness) userToken() string {
	return testutil.MakeTestToken(h.userID, h.tenantID, "user@test.de", "user")
}

func (h *testHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func (h *testHarness) seedProject(name, status string) *domain.Project {
	now := time.Now()
	sd := now
	ed := now.Add(48 * time.Hour)
	p := &domain.Project{
		ID:        uuid.New(),
		TenantID:  h.tenantID,
		Name:      name,
		Status:    status,
		Color:     "#3b82f6",
		Currency:  "EUR",
		StartDate: &sd,
		EndDate:   &ed,
		CreatedAt: now,
		UpdatedAt: now,
	}
	h.projectRepo.seed(p)
	return p
}

// =========================================================================
// Health
// =========================================================================

func TestHealth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/health", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
}

// =========================================================================
// Project CRUD
// =========================================================================

func TestCreateProject_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/projects", map[string]any{
		"name":   "Konzert Nuernberg",
		"budget": 5000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Konzert Nuernberg")
}

func TestCreateProject_MissingName(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/projects", map[string]any{
		"budget": 5000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCreateProject_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/projects", map[string]any{
		"name": "Test",
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestCreateProject_UserRoleForbidden(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/projects", map[string]any{
		"name": "Test",
	})
	req.Header.Set("Authorization", "Bearer "+h.userToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 403)
}

func TestGetProject_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Messe Frankfurt", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/"+p.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Messe Frankfurt")
}

func TestGetProject_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/projects/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestGetProject_InvalidUUID(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/projects/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestListProjects_Success(t *testing.T) {
	h := newTestHarness()
	h.seedProject("P1", domain.ProjectStatusInquiry)
	h.seedProject("P2", domain.ProjectStatusActive)

	req := testutil.NewJSONRequest("GET", "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "P1")
	testutil.AssertBodyContains(t, w, "P2")
}

func TestListProjects_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/projects", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestUpdateProject_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Old Name", domain.ProjectStatusInquiry)

	newName := "New Name"
	req := testutil.NewJSONRequest("PUT", "/api/v1/projects/"+p.ID.String(), map[string]any{
		"name": newName,
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "New Name")
}

func TestUpdateProject_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("PUT", "/api/v1/projects/"+uuid.New().String(), map[string]any{
		"name": "X",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestDeleteProject_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("To Delete", domain.ProjectStatusInquiry)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/projects/"+p.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	req.Header.Set("Idempotency-Key", uuid.NewString())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestDeleteProject_ManagerForbidden(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("No Delete", domain.ProjectStatusInquiry)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/projects/"+p.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestDeleteProject_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("DELETE", "/api/v1/projects/"+uuid.New().String(), nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestUpdateProjectStatus_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Status Test", domain.ProjectStatusInquiry)

	req := testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", map[string]any{
		"status": domain.ProjectStatusOfferSent,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestUpdateProjectStatus_InvalidTransition(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Status Test", domain.ProjectStatusInquiry)

	req := testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", map[string]any{
		"status": domain.ProjectStatusCompleted,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestUpdateProjectStatus_InvalidStatus(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Status Test", domain.ProjectStatusInquiry)

	req := testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", map[string]any{
		"status": "nonexistent_status",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// =========================================================================
// Search
// =========================================================================

func TestSearchProjects_Success(t *testing.T) {
	h := newTestHarness()
	h.seedProject("Konzert ABC", domain.ProjectStatusActive)

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/search?q=Konzert", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestSearchProjects_MissingQuery(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/search", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// =========================================================================
// Calendar
// =========================================================================

func TestGetCalendar_Success(t *testing.T) {
	h := newTestHarness()
	h.seedProject("Cal Event", domain.ProjectStatusActive)

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/calendar?from=2020-01-01&to=2030-12-31", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestGetCalendar_MissingParams(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/calendar", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestExportICS_Success(t *testing.T) {
	h := newTestHarness()
	h.seedProject("ICS Event", domain.ProjectStatusActive)

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/calendar.ics?from=2020-01-01&to=2030-12-31", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "BEGIN:VCALENDAR")
}

func TestExportICS_MissingParams(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/calendar.ics?from=2020-01-01", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// =========================================================================
// Project Equipment
// =========================================================================

func TestAddEquipment_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Equip Test", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("POST", "/api/v1/projects/"+p.ID.String()+"/equipment", map[string]any{
		"equipment_id": uuid.New().String(),
		"quantity":     2,
		"operation_id": uuid.New().String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

func TestAddEquipment_NoAuth(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Equip Test", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("POST", "/api/v1/projects/"+p.ID.String()+"/equipment", map[string]any{
		"equipment_id": uuid.New().String(),
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestRemoveEquipment_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Equip Test", domain.ProjectStatusConfirmed)

	peID := uuid.New()
	h.rentalCore.allocations = []rental.Allocation{{
		ID:          peID,
		ProjectID:   p.ID,
		EquipmentID: uuid.New(),
		Quantity:    1,
		Status:      domain.PEStatusPlanned,
	}}

	req := testutil.NewJSONRequest("DELETE", "/api/v1/projects/"+p.ID.String()+"/equipment/"+peID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	req.Header.Set("Idempotency-Key", uuid.New().String())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestListEquipment_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Equip Test", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/"+p.ID.String()+"/equipment", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// =========================================================================
// Packlists (via project route)
// =========================================================================

func TestListPacklistsByProject_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("PL Project", domain.ProjectStatusConfirmed)

	h.packlistRepo.seedPacklist(&domain.Packlist{
		ID:        uuid.New(),
		ProjectID: p.ID,
		TenantID:  h.tenantID,
		Name:      "Packliste A",
		Status:    domain.PacklistStatusDraft,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/projects/"+p.ID.String()+"/packlists", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Packliste A")
}
