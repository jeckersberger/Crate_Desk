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
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/application"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

// ---------------------------------------------------------------------------
// Test harness
// ---------------------------------------------------------------------------

type reportingHarness struct {
	router     http.Handler
	defRepo    *mockDefinitionRepo
	snapRepo   *mockSnapshotRepo
	widgetRepo *mockWidgetRepo
	kpiRepo    *mockKPIRepo
	userID     uuid.UUID
	tenantID   uuid.UUID
}

func newReportingHarness() *reportingHarness {
	defRepo := &mockDefinitionRepo{}
	snapRepo := &mockSnapshotRepo{}
	widgetRepo := &mockWidgetRepo{}
	kpiRepo := &mockKPIRepo{}
	logger := zerolog.Nop()

	defSvc := application.NewDefinitionService(defRepo, logger)
	snapSvc := application.NewSnapshotService(snapRepo, defRepo, logger)
	widgetSvc := application.NewWidgetService(widgetRepo, logger)
	kpiSvc := application.NewKPIService(kpiRepo, sourceFunc(testMetrics), logger)

	defHandler := httphandler.NewDefinitionHandler(defSvc, logger)
	snapHandler := httphandler.NewSnapshotHandler(snapSvc, logger)
	widgetHandler := httphandler.NewWidgetHandler(widgetSvc, logger)
	kpiHandler := httphandler.NewKPIHandler(kpiSvc, logger)

	noop := func(next http.Handler) http.Handler { return next }
	healthFn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	router := httphandler.NewRouter(
		defHandler,
		snapHandler,
		widgetHandler,
		kpiHandler,
		healthFn, healthFn,
		testutil.TestJWTMiddleware(),
		noop, noop, noop,
	)

	uid := uuid.New()
	tid := uuid.New()
	return &reportingHarness{
		router:     router,
		defRepo:    defRepo,
		snapRepo:   snapRepo,
		widgetRepo: widgetRepo,
		kpiRepo:    kpiRepo,
		userID:     uid,
		tenantID:   tid,
	}
}

func (h *reportingHarness) doRequest(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// ---------------------------------------------------------------------------
// GET /api/v1/report-definitions
// ---------------------------------------------------------------------------

func TestListDefinitions_OK(t *testing.T) {
	h := newReportingHarness()
	h.defRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.DefinitionFilter) ([]*domain.ReportDefinition, int64, error) {
		return []*domain.ReportDefinition{{ID: uuid.New(), Name: "Monthly Revenue"}}, 1, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/report-definitions", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Monthly Revenue")
}

func TestListDefinitions_Unauthorized(t *testing.T) {
	h := newReportingHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/report-definitions", nil)
	w := h.doRequest(req)
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}

// ---------------------------------------------------------------------------
// GET /api/v1/report-definitions/{id}
// ---------------------------------------------------------------------------

func TestGetDefinition_OK(t *testing.T) {
	h := newReportingHarness()
	defID := uuid.New()
	h.defRepo.getByIDFn = func(_ context.Context, id, _ uuid.UUID) (*domain.ReportDefinition, error) {
		return &domain.ReportDefinition{ID: id, Name: "Utilization"}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/report-definitions/"+defID.String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Utilization")
}

func TestGetDefinition_NotFound(t *testing.T) {
	h := newReportingHarness()
	h.defRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.ReportDefinition, error) {
		return nil, fmt.Errorf("report definition not found")
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/report-definitions/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// GET /api/v1/report-snapshots
// ---------------------------------------------------------------------------

func TestListSnapshots_OK(t *testing.T) {
	h := newReportingHarness()
	h.snapRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.SnapshotFilter) ([]*domain.ReportSnapshot, int64, error) {
		return []*domain.ReportSnapshot{{ID: uuid.New(), Title: "Q1 Report"}}, 1, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/report-snapshots", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Q1 Report")
}

// ---------------------------------------------------------------------------
// GET /api/v1/report-snapshots/{id}
// ---------------------------------------------------------------------------

func TestGetSnapshot_OK(t *testing.T) {
	h := newReportingHarness()
	h.snapRepo.getByIDFn = func(_ context.Context, id, _ uuid.UUID) (*domain.ReportSnapshot, error) {
		return &domain.ReportSnapshot{ID: id, Title: "Annual"}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/report-snapshots/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Annual")
}

func TestGetSnapshot_NotFound(t *testing.T) {
	h := newReportingHarness()
	h.snapRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.ReportSnapshot, error) {
		return nil, fmt.Errorf("report snapshot not found")
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/report-snapshots/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// GET /api/v1/dashboard-widgets
// ---------------------------------------------------------------------------

func TestListWidgets_OK(t *testing.T) {
	h := newReportingHarness()
	h.widgetRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.WidgetFilter) ([]*domain.DashboardWidget, int64, error) {
		return []*domain.DashboardWidget{{ID: uuid.New(), Name: "Revenue Chart"}}, 1, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/dashboard-widgets", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Revenue Chart")
}

func TestListWidgets_Unauthorized(t *testing.T) {
	h := newReportingHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/dashboard-widgets", nil)
	w := h.doRequest(req)
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}

// ---------------------------------------------------------------------------
// GET /api/v1/reporting/kpis
// ---------------------------------------------------------------------------

func TestGetLatestKPIs_OK(t *testing.T) {
	h := newReportingHarness()
	h.kpiRepo.getLatestFn = func(_ context.Context, _ uuid.UUID) (*domain.KPISnapshot, error) {
		return &domain.KPISnapshot{ID: uuid.New(), SnapshotDate: "2026-04-13", ActiveProjects: 5}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/reporting/kpis", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "2026-04-13")
}

// ---------------------------------------------------------------------------
// GET /api/v1/reporting/kpis/history
// ---------------------------------------------------------------------------

func TestGetKPIHistory_OK(t *testing.T) {
	h := newReportingHarness()
	h.kpiRepo.getHistoryFn = func(_ context.Context, _ uuid.UUID, _, _ string) ([]*domain.KPISnapshot, error) {
		return []*domain.KPISnapshot{
			{ID: uuid.New(), SnapshotDate: "2026-04-12"},
			{ID: uuid.New(), SnapshotDate: "2026-04-13"},
		}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/reporting/kpis/history?from=2026-04-01&to=2026-04-13", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "2026-04-12")
}

func TestGetKPIHistory_Unauthorized(t *testing.T) {
	h := newReportingHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/reporting/kpis/history", nil)
	w := h.doRequest(req)
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}
