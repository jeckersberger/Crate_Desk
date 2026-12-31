package httphandler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type reportStoreStub struct {
	rentalStoreStub
	reportTenant uuid.UUID
	from, to     string
}

func (s *reportStoreStub) EquipmentUsage(_ context.Context, tenant uuid.UUID, from, to, _ string) ([]domain.EquipmentUsage, error) {
	s.reportTenant, s.from, s.to = tenant, from, to
	return []domain.EquipmentUsage{}, nil
}

func (s *reportStoreStub) OutstandingRentals(_ context.Context, tenant uuid.UUID) ([]domain.OutstandingRental, error) {
	s.reportTenant = tenant
	return []domain.OutstandingRental{}, nil
}

func TestReportRoutesRolesAndTenant(t *testing.T) {
	tenant := uuid.New()
	pass := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }
	send := func(store *reportStoreStub, role, path string) int {
		router := httphandler.NewRouter(nil, nil, nil, nil, nil, nil, nil, nil, health, health, testutil.TestJWTMiddleware(), pass, pass, pass, httphandler.NewRentalHandler(store, "", ""))
		req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/rental/report/"+path, nil)
		if role != "" {
			testutil.WithAuth(req, uuid.New(), tenant, "x@example.test", role)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	for role, want := range map[string][2]int{"": {401, 401}, "viewer": {403, 200}, "user": {403, 200}, "manager": {200, 200}, "admin": {200, 200}} {
		store := &reportStoreStub{}
		if got := send(store, role, "equipment?from=2026-01-01&to=2026-01-31"); got != want[0] {
			t.Errorf("equipment as %q: %d", role, got)
		}
		if want[0] == 200 && (store.reportTenant != tenant || store.from != "2026-01-01" || store.to != "2026-01-31") {
			t.Errorf("request: %+v", store)
		}
		if got := send(store, role, "outstanding"); got != want[1] {
			t.Errorf("outstanding as %q: %d", role, got)
		}
	}
	for _, query := range []string{"", "?from=2026-02-01&to=2026-01-01", "?from=2000-01-01&to=2026-01-01", "?from=x&to=2026-01-01"} {
		if got := send(&reportStoreStub{}, "admin", "equipment"+query); got != 400 {
			t.Errorf("%q: %d", query, got)
		}
	}
}
