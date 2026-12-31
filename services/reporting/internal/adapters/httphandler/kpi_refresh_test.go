package httphandler_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

type sourceFunc func(ctx context.Context, authorization, from, to string) (*domain.Metrics, error)

func (f sourceFunc) Collect(ctx context.Context, authorization, from, to string) (*domain.Metrics, error) {
	return f(ctx, authorization, from, to)
}

func testMetrics(context.Context, string, string, string) (*domain.Metrics, error) {
	m := &domain.Metrics{
		EquipmentStatus: map[string]int{"available": 5, "checked_out": 2, "in_transit": 1, "retired": 90},
		ProjectStatus:   map[string]int{"confirmed": 1, "active": 2, "cancelled": 7},
		CustomerCount:   4,
	}
	m.Invoices.InvoicedNet, m.Invoices.OpenAmount, m.Invoices.OverdueAmount = 100000, 50000, 20000
	return m, nil
}

func TestRefreshKPIs(t *testing.T) {
	h := newReportingHarness()
	var stored *domain.KPISnapshot
	h.kpiRepo.upsertFn = func(_ context.Context, s *domain.KPISnapshot) error { stored = s; return nil }
	call := func(role string) int {
		req := testutil.WithAuth(testutil.NewJSONRequest(http.MethodPost, "/api/v1/reporting/kpis/refresh", nil), h.userID, h.tenantID, "a@test.de", role)
		return h.doRequest(req).Code
	}
	if got := call("user"); got != http.StatusForbidden || stored != nil {
		t.Fatalf("user darf neu berechnen: %d", got)
	}
	if got := call("manager"); got != http.StatusOK {
		t.Fatalf("Status %d", got)
	}
	if stored.TenantID != h.tenantID || stored.ActiveProjects != 3 || stored.TotalEquipment != 8 || stored.EquipmentOutCount != 3 || stored.UtilizationPct != 38 || stored.OverdueInvoicesAmount != 20000 || stored.CustomerCount != 4 {
		t.Fatalf("Kennzahlen: %+v", stored)
	}
}

func TestLatestKPIsWithoutData(t *testing.T) {
	h := newReportingHarness()
	h.kpiRepo.getLatestFn = func(context.Context, uuid.UUID) (*domain.KPISnapshot, error) { return nil, apperrors.ErrNotFound }
	w := h.doRequest(testutil.WithAuth(testutil.NewJSONRequest(http.MethodGet, "/api/v1/reporting/kpis", nil), h.userID, h.tenantID, "a@test.de", "user"))
	testutil.AssertStatus(t, w, http.StatusForbidden)
	w = h.doRequest(testutil.WithAuth(testutil.NewJSONRequest(http.MethodGet, "/api/v1/reporting/kpis", nil), h.userID, h.tenantID, "a@test.de", "manager"))
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyNotContains(t, w, "active_projects")
	w = h.doRequest(testutil.WithAuth(testutil.NewJSONRequest(http.MethodGet, "/api/v1/reporting/kpis/history?from=x", nil), h.userID, h.tenantID, "a@test.de", "manager"))
	testutil.AssertStatus(t, w, http.StatusBadRequest)
}
