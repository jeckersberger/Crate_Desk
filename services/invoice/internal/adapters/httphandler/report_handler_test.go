package httphandler_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type memReports struct{}

func (memReports) ByCustomer(context.Context, uuid.UUID, string, string) ([]*domain.CustomerRevenue, error) {
	return []*domain.CustomerRevenue{{CustomerName: "Stadt Musterau", InvoicedNet: 12345}}, nil
}

func (memReports) ByProject(context.Context, uuid.UUID) ([]*domain.ProjectBilling, error) {
	return []*domain.ProjectBilling{}, nil
}

func (memReports) ByEquipment(context.Context, uuid.UUID, string, string) (*domain.EquipmentRevenueReport, error) {
	return &domain.EquipmentRevenueReport{Rows: []*domain.EquipmentRevenue{}}, nil
}

func TestReportsAreForManagementOnly(t *testing.T) {
	h := newTestHarness()
	period := "?from=2026-01-01&to=2026-12-31"
	for _, path := range []string{"customers" + period, "projects", "equipment" + period} {
		for role, want := range map[string]int{"admin": http.StatusOK, "manager": http.StatusOK, "user": http.StatusForbidden, "viewer": http.StatusForbidden, "": http.StatusUnauthorized} {
			req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/invoices/report/"+path, nil)
			if role != "" {
				testutil.WithAuth(req, uuid.New(), h.tenantID, "x@test.de", role)
			}
			if w := h.do(req); w.Code != want {
				t.Errorf("%s als %q: %d statt %d", path, role, w.Code, want)
			}
		}
	}
	testutil.AssertStatus(t, h.as(http.MethodGet, "/api/v1/invoices/report/customers?from=2026-12-31&to=2026-01-01", nil), http.StatusBadRequest)
	testutil.AssertStatus(t, h.as(http.MethodGet, "/api/v1/invoices/report/equipment", nil), http.StatusBadRequest)
}
