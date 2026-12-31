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
	"github.com/jeckersberger/EquipFlow/services/transport/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/application"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

type transportHarness struct {
	router      http.Handler
	vehicleRepo *mockVehicleRepo
	orderRepo   *mockOrderRepo
	itemRepo    *mockItemRepo
	costRepo    *mockCostRepo
	userID      uuid.UUID
	tenantID    uuid.UUID
}

func newTransportHarness() *transportHarness {
	vRepo := &mockVehicleRepo{}
	oRepo := &mockOrderRepo{}
	iRepo := &mockItemRepo{}
	cRepo := &mockCostRepo{}
	logger := zerolog.Nop()

	vSvc := application.NewVehicleService(vRepo, oRepo, mockTx{}, logger)
	oSvc := application.NewOrderService(application.OrderRepositories{
		Orders: oRepo, Items: iRepo, Costs: cRepo, Events: &mockEventRepo{}, Proofs: &mockProofRepo{}, Vehicles: vRepo, Tx: mockTx{},
	}, logger)

	vHandler := httphandler.NewVehicleHandler(vSvc)
	oHandler := httphandler.NewOrderHandler(oSvc)

	noop := func(next http.Handler) http.Handler { return next }
	healthFn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	router := httphandler.NewRouter(vHandler, oHandler, httphandler.NewRouteHandler(nil), healthFn, healthFn,
		testutil.TestJWTMiddleware(), noop, noop, noop)

	return &transportHarness{router: router, vehicleRepo: vRepo, orderRepo: oRepo, itemRepo: iRepo, costRepo: cRepo, userID: uuid.New(), tenantID: uuid.New()}
}

func (h *transportHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func TestListVehicles_OK(t *testing.T) {
	h := newTransportHarness()
	h.vehicleRepo.listFn = func(_ context.Context, _ uuid.UUID) ([]*domain.Vehicle, error) {
		return []*domain.Vehicle{{ID: uuid.New(), Name: "Sprinter"}}, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/vehicles", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestListVehicles_Unauthorized(t *testing.T) {
	h := newTransportHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/vehicles", nil)
	testutil.AssertStatus(t, h.do(req), http.StatusUnauthorized)
}

func TestGetVehicle_NotFound(t *testing.T) {
	h := newTransportHarness()
	h.vehicleRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.Vehicle, error) {
		return nil, fmt.Errorf("vehicle not found")
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/vehicles/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusNotFound)
}

func TestCreateVehicle_OK(t *testing.T) {
	h := newTransportHarness()
	body := map[string]interface{}{"name": "Crafter", "type": "van"}
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/vehicles", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusCreated)
}

func TestDeleteVehicle_OK(t *testing.T) {
	h := newTransportHarness()
	req := testutil.NewJSONRequest(http.MethodDelete, "/api/v1/vehicles/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestListOrders_OK(t *testing.T) {
	h := newTransportHarness()
	h.orderRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.TransportOrderFilter) ([]*domain.TransportOrder, int64, error) {
		return []*domain.TransportOrder{{ID: uuid.New(), Type: "delivery"}}, 1, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/transport-orders", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "delivery")
}

func TestGetOrder_NotFound(t *testing.T) {
	h := newTransportHarness()
	h.orderRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.TransportOrder, error) {
		return nil, fmt.Errorf("transport order not found")
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/transport-orders/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusNotFound)
}

func TestCreateOrder_OK(t *testing.T) {
	h := newTransportHarness()
	body := map[string]interface{}{"type": "delivery", "pickup_address": "Warehouse A", "delivery_address": "Venue B",
		"scheduled_at": "2026-05-01T08:00:00+02:00", "arrival_at": "2026-05-01T12:00:00+02:00"}
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/transport-orders", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusCreated)
}

func TestListItems_OK(t *testing.T) {
	h := newTransportHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/transport-orders/"+uuid.New().String()+"/items", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestListCosts_OK(t *testing.T) {
	h := newTransportHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/transport-orders/"+uuid.New().String()+"/costs", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}
