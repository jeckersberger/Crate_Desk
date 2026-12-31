package httphandler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// ---------------------------------------------------------------------------
// Test Harness
// ---------------------------------------------------------------------------

type testHarness struct {
	router             *chi.Mux
	memberRepo         *mockCrewMemberRepo
	assignmentRepo     *mockAssignmentRepo
	bookingRequestRepo *mockBookingRequestRepo
	qualificationRepo  *mockQualificationRepo
	timeEntryRepo      *mockTimeEntryRepo
	availabilityRepo   *mockAvailabilityRepo
	blockRepo          *mockAvailabilityBlockRepo
	skillMatchRepo     *mockSkillMatchRepo
	tenantID           uuid.UUID
	userID             uuid.UUID
}

func newTestHarness() *testHarness {
	logger := zerolog.New(os.Stderr).Level(zerolog.Disabled)

	memberRepo := newMockCrewMemberRepo()
	assignmentRepo := newMockAssignmentRepo()
	bookingRequestRepo := newMockBookingRequestRepo(assignmentRepo)
	qualificationRepo := newMockQualificationRepo()
	timeEntryRepo := newMockTimeEntryRepo()
	availabilityRepo := newMockAvailabilityRepo()
	blockRepo := newMockAvailabilityBlockRepo()
	skillMatchRepo := newMockSkillMatchRepo()

	crewService := application.NewCrewService(memberRepo, logger)
	assignmentService := application.NewAssignmentService(assignmentRepo, memberRepo, logger)
	bookingRequestService := application.NewBookingRequestService(bookingRequestRepo, assignmentRepo, memberRepo, logger)
	qualificationService := application.NewQualificationService(qualificationRepo, memberRepo, logger)
	timeTrackingService := application.NewTimeTrackingService(timeEntryRepo, memberRepo, assignmentRepo, knownProjects{}, logger)
	availabilityService := application.NewAvailabilityService(availabilityRepo, memberRepo, logger)
	blockService := application.NewAvailabilityBlockService(blockRepo, memberRepo, logger)
	skillMatchService := application.NewSkillMatchService(skillMatchRepo, logger)

	crewHandler := httphandler.NewCrewHandler(crewService, logger)
	assignmentHandler := httphandler.NewAssignmentHandler(assignmentService, logger)
	bookingRequestHandler := httphandler.NewBookingRequestHandler(bookingRequestService, logger)
	qualificationHandler := httphandler.NewQualificationHandler(qualificationService, logger)
	timeTrackingHandler := httphandler.NewTimeTrackingHandler(timeTrackingService, logger)
	availabilityHandler := httphandler.NewAvailabilityHandler(availabilityService, logger)
	blockHandler := httphandler.NewAvailabilityBlockHandler(blockService, logger)
	skillMatchHandler := httphandler.NewSkillMatchHandler(skillMatchService, logger)

	healthHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	})
	noopMiddleware := func(next http.Handler) http.Handler { return next }

	router := httphandler.NewRouter(
		crewHandler,
		assignmentHandler,
		qualificationHandler,
		timeTrackingHandler,
		availabilityHandler,
		blockHandler,
		skillMatchHandler,
		bookingRequestHandler,
		httphandler.NewAccountHandler(nil),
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
		router:             router,
		memberRepo:         memberRepo,
		assignmentRepo:     assignmentRepo,
		bookingRequestRepo: bookingRequestRepo,
		qualificationRepo:  qualificationRepo,
		timeEntryRepo:      timeEntryRepo,
		availabilityRepo:   availabilityRepo,
		blockRepo:          blockRepo,
		skillMatchRepo:     skillMatchRepo,
		tenantID:           tenantID,
		userID:             userID,
	}
}

func (h *testHarness) adminToken() string {
	return testutil.MakeTestToken(h.userID, h.tenantID, "admin@test.de", "admin")
}

func (h *testHarness) managerToken() string {
	return testutil.MakeTestToken(h.userID, h.tenantID, "manager@test.de", "manager")
}

func (h *testHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func (h *testHarness) seedMember(firstName, lastName string) *domain.CrewMember {
	m := &domain.CrewMember{
		ID:         uuid.New(),
		TenantID:   h.tenantID,
		FirstName:  firstName,
		LastName:   lastName,
		Email:      firstName + "@test.de",
		Role:       "technician",
		Skills:     []string{"rigging"},
		HourlyRate: 2500,
		IsActive:   true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	h.memberRepo.members[m.ID] = m
	return m
}

func (h *testHarness) seedAssignment(memberID, projectID uuid.UUID) *domain.CrewAssignment {
	a := &domain.CrewAssignment{
		ID:           uuid.New(),
		CrewMemberID: memberID,
		ProjectID:    projectID,
		TenantID:     h.tenantID,
		Role:         "technician",
		StartDate:    "2026-10-10",
		EndDate:      "2026-10-11",
		Status:       domain.AssignmentStatusPlanned,
		CreatedAt:    time.Now(),
	}
	h.assignmentRepo.assignments[a.ID] = a
	return a
}

func (h *testHarness) createBooking(t *testing.T, assignmentID uuid.UUID) string {
	t.Helper()
	req := testutil.NewJSONRequest("POST", "/api/v1/crew-booking-requests", map[string]any{
		"assignment_id": assignmentID.String(), "project_name": "Stadtfest", "location": "Marktplatz", "message": "Bitte bestätigen",
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusCreated)
	var payload struct {
		Data struct {
			ResponseToken string `json:"response_token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(w.Body).Decode(&payload); err != nil || len(payload.Data.ResponseToken) != 43 {
		t.Fatalf("expected response token, decode error=%v body=%s", err, w.Body.String())
	}
	return payload.Data.ResponseToken
}

// ===========================================================================
// Crew member endpoint tests
// ===========================================================================

func TestCrew_List_Success(t *testing.T) {
	h := newTestHarness()
	h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("GET", "/api/v1/crew", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Mustermann")
	// Auswahllisten anderer Seiten erwarten die Seitenangaben.
	testutil.AssertBodyContains(t, w, `"total":1`)
}

func TestCrew_List_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestCrew_Get_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/"+m.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Mustermann")
}

func TestCrew_Get_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestCrew_Get_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCrew_Create_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew", map[string]any{
		"first_name":  "Anna",
		"last_name":   "Schmidt",
		"role":        "technician",
		"hourly_rate": 3000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Schmidt")
}

func TestCrew_Create_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew", map[string]any{
		"first_name": "Anna",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCrew_Update_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("PUT", "/api/v1/crew/"+m.ID.String(), map[string]any{
		"first_name": "Maximilian",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Maximilian")
}

func TestCrew_Delete_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/crew/"+m.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestCrew_Delete_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/crew/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ===========================================================================
// Assignment endpoint tests
// ===========================================================================

func TestAssignment_CreateForMember_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")
	projectID := uuid.New()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+m.ID.String()+"/assignments", map[string]any{
		"project_id": projectID.String(),
		"role":       "technician",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, projectID.String())
}

func TestAssignment_CreateForMember_MemberNotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+uuid.New().String()+"/assignments", map[string]any{
		"project_id": uuid.New().String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestAssignment_CreateForMember_MissingProject(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+member.ID.String()+"/assignments", map[string]any{"role": "Techniker"})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	testutil.AssertStatus(t, h.do(req), http.StatusBadRequest)
}

func TestAssignment_CreateForMember_InvalidStatus(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+member.ID.String()+"/assignments", map[string]any{"project_id": uuid.New(), "status": "maybe"})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	testutil.AssertStatus(t, h.do(req), http.StatusBadRequest)
}

func TestAssignment_CreateForMember_EndBeforeStart(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+member.ID.String()+"/assignments", map[string]any{"project_id": uuid.New(), "start_date": "2026-10-11", "end_date": "2026-10-10"})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	testutil.AssertStatus(t, h.do(req), http.StatusBadRequest)
}

func TestAssignment_ListForMember_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")
	projectID := uuid.New()
	h.seedAssignment(m.ID, projectID)

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/"+m.ID.String()+"/assignments", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAssignment_ListAll_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")
	projectID := uuid.New()
	h.seedAssignment(m.ID, projectID)

	req := testutil.NewJSONRequest("GET", "/api/v1/crew-assignments", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAssignment_ListAll_WithProjectFilter(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew-assignments?project_id="+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAssignment_ListAll_InvalidProjectID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew-assignments?project_id=not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ===========================================================================
// Booking request endpoint tests
// ===========================================================================

func TestBookingRequest_CreateListAndPublicDetails(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	assignment := h.seedAssignment(member.ID, uuid.New())
	token := h.createBooking(t, assignment.ID)

	details := testutil.NewJSONRequest("GET", "/api/v1/crew-booking-requests/"+token+"/details", nil)
	w := h.do(details)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Stadtfest")
	testutil.AssertBodyContains(t, w, "Max Mustermann")

	list := testutil.NewJSONRequest("GET", "/api/v1/crew-booking-requests", nil)
	list.Header.Set("Authorization", "Bearer "+h.adminToken())
	w = h.do(list)
	testutil.AssertStatus(t, w, http.StatusOK)
	if strings.Contains(w.Body.String(), token) || strings.Contains(w.Body.String(), "token_hash") {
		t.Fatal("booking list must not expose response credentials")
	}
	testutil.AssertBodyContains(t, w, "crew_member_email")

	list = testutil.NewJSONRequest("GET", "/api/v1/crew-booking-requests", nil)
	list.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), h.tenantID, "a@example.test", "user"))
	w = h.do(list)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Max Mustermann")
	testutil.AssertBodyNotContains(t, w, "crew_member_email")
}

func TestBookingRequest_CreateRequiresManager(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	assignment := h.seedAssignment(member.ID, uuid.New())
	req := testutil.NewJSONRequest("POST", "/api/v1/crew-booking-requests", map[string]any{
		"assignment_id": assignment.ID.String(), "project_name": "Stadtfest",
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}

func TestBookingRequest_AcceptConfirmsAssignmentAndIsIdempotent(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	assignment := h.seedAssignment(member.ID, uuid.New())
	token := h.createBooking(t, assignment.ID)

	respond := func(status string) *httptest.ResponseRecorder {
		req := testutil.NewJSONRequest("POST", "/api/v1/crew-booking-requests/"+token+"/respond", map[string]any{"status": status})
		return h.do(req)
	}
	w := respond("accepted")
	testutil.AssertStatus(t, w, http.StatusOK)
	if assignment.Status != domain.AssignmentStatusConfirmed {
		t.Fatalf("expected confirmed assignment, got %s", assignment.Status)
	}
	testutil.AssertStatus(t, respond("accepted"), http.StatusOK)
	testutil.AssertStatus(t, respond("declined"), http.StatusConflict)
}

func TestBookingRequest_AlternativeRequiresMessage(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	assignment := h.seedAssignment(member.ID, uuid.New())
	token := h.createBooking(t, assignment.ID)
	req := testutil.NewJSONRequest("POST", "/api/v1/crew-booking-requests/"+token+"/respond", map[string]any{"status": "alternative"})
	testutil.AssertStatus(t, h.do(req), http.StatusBadRequest)
}

func TestBookingRequest_DuplicatePendingRejected(t *testing.T) {
	h := newTestHarness()
	member := h.seedMember("Max", "Mustermann")
	assignment := h.seedAssignment(member.ID, uuid.New())
	h.createBooking(t, assignment.ID)
	req := testutil.NewJSONRequest("POST", "/api/v1/crew-booking-requests", map[string]any{
		"assignment_id": assignment.ID.String(), "project_name": "Stadtfest",
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	testutil.AssertStatus(t, h.do(req), http.StatusConflict)
}

// ===========================================================================
// Qualification endpoint tests
// ===========================================================================

func TestQualification_CreateForMember_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+m.ID.String()+"/qualifications", map[string]any{
		"name": "Gabelstaplerschein",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Gabelstaplerschein")
}

func TestQualification_CreateForMember_MissingName(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+m.ID.String()+"/qualifications", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestQualification_ListForMember_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/"+m.ID.String()+"/qualifications", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// ===========================================================================
// Time tracking endpoint tests
// ===========================================================================

func TestTimeTracking_CheckIn_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/time-tracking/check-in", map[string]any{
		"crew_member_id": m.ID.String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "active")
}

func TestTimeTracking_CheckIn_MissingMemberID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/time-tracking/check-in", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestTimeTracking_CreateEntry_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/time-tracking/entries", map[string]any{
		"crew_member_id": m.ID.String(),
		"check_in_time":  "2026-10-01T08:00:00+02:00",
		"check_out_time": "2026-10-01T17:00:00+02:00",
		"break_minutes":  30,
		"notes":          "Lagerdienst",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "completed")
	testutil.AssertBodyContains(t, w, "510")
}

func TestTimeTracking_CreateEntry_InvalidRange(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/time-tracking/entries", map[string]any{
		"crew_member_id": m.ID.String(),
		"check_in_time":  "2026-10-01T17:00:00+02:00",
		"check_out_time": "2026-10-01T08:00:00+02:00",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestTimeTracking_CheckOut_NoActiveEntry(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/time-tracking/check-out", map[string]any{
		"crew_member_id": m.ID.String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestTimeTracking_GetActive_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/time-tracking/active/"+m.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestTimeTracking_ListEntries_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/time-tracking/entries", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestTimeTracking_ListEntries_WithMemberFilter(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/time-tracking/entries?member_id="+m.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestTimeTracking_ListEntries_WithProjectFilter(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/time-tracking/entries?project_id="+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestTimeTracking_Export_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/time-tracking/export", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	if ct := w.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("expected Content-Type text/csv, got %s", ct)
	}
}

// ===========================================================================
// Availability endpoint tests
// ===========================================================================

func TestAvailability_Set_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/availability", map[string]any{
		"crew_member_id": m.ID.String(),
		"date":           "2026-05-01",
		"status":         "available",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "available")
}

func TestAvailability_Set_InvalidStatus(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/availability", map[string]any{
		"crew_member_id": m.ID.String(),
		"date":           "2026-05-01",
		"status":         "invalid_status",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailability_ListAll_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/availability?from=2026-05-01&to=2026-05-31", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAvailability_ListForMember_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/"+m.ID.String()+"/availability?from=2026-05-01&to=2026-05-31", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// ===========================================================================
// Availability Block endpoint tests
// ===========================================================================

func TestAvailabilityBlock_Create_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+m.ID.String()+"/availability-blocks", map[string]any{
		"block_type": "vacation",
		"start_date": "2026-06-01",
		"end_date":   "2026-06-14",
		"notes":      "Sommerurlaub",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "vacation")
}

func TestAvailabilityBlock_Create_InvalidBlockType(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/"+m.ID.String()+"/availability-blocks", map[string]any{
		"block_type": "invalid_type",
		"start_date": "2026-06-01",
		"end_date":   "2026-06-14",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityBlock_ListForMember_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/"+m.ID.String()+"/availability-blocks?from=2026-05-01&to=2026-07-31", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAvailabilityBlock_Delete_Success(t *testing.T) {
	h := newTestHarness()
	m := h.seedMember("Max", "Mustermann")
	block := &domain.AvailabilityBlock{
		ID:           uuid.New(),
		TenantID:     h.tenantID,
		CrewMemberID: m.ID,
		BlockType:    domain.BlockTypeVacation,
		StartDate:    "2026-06-01",
		EndDate:      "2026-06-14",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	h.blockRepo.blocks[block.ID] = block

	req := testutil.NewJSONRequest("DELETE", "/api/v1/crew/"+m.ID.String()+"/availability-blocks/"+block.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestAvailabilityBlock_ListAll_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/crew/availability-blocks?from=2026-05-01&to=2026-07-31", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// ===========================================================================
// Skill match endpoint tests
// ===========================================================================

func TestSkillMatch_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/match-skills", map[string]any{
		"required_skills": []map[string]any{
			{"skill": "rigging", "count": 2},
		},
		"date_from": "2026-05-01",
		"date_to":   "2026-05-31",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "matches")
}

func TestSkillMatch_MissingSkills(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/match-skills", map[string]any{
		"required_skills": []map[string]any{},
		"date_from":       "2026-05-01",
		"date_to":         "2026-05-31",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestSkillMatch_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/crew/match-skills", map[string]any{
		"required_skills": []map[string]any{
			{"skill": "rigging", "count": 1},
		},
		"date_from": "2026-05-01",
		"date_to":   "2026-05-31",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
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
