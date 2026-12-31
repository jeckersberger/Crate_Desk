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
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/application"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// ---------------------------------------------------------------------------
// Test Harness
// ---------------------------------------------------------------------------

type testHarness struct {
	router        *chi.Mux
	warehouseRepo *mockWarehouseRepo
	zoneRepo      *mockZoneRepo
	rackRepo      *mockRackRepo
	locationRepo  *mockLocationRepo
	movementRepo  *mockMovementRepo
	checkRepo     *mockInventoryCheckRepo
	transferRepo  *mockTransferRepo
	stock         *mockStock
	tenantID      uuid.UUID
	userID        uuid.UUID
}

func newTestHarness() *testHarness {
	logger := zerolog.New(os.Stderr).Level(zerolog.Disabled)

	warehouseRepo := newMockWarehouseRepo()
	zoneRepo := newMockZoneRepo()
	rackRepo := newMockRackRepo()
	locationRepo := newMockLocationRepo()
	movementRepo := newMockMovementRepo()
	checkRepo := newMockInventoryCheckRepo()
	transferRepo := newMockTransferRepo()
	stock := &mockStock{}

	warehouseService := application.NewWarehouseService(warehouseRepo, stock, logger)
	zoneService := application.NewZoneService(zoneRepo, warehouseRepo, logger)
	rackService := application.NewRackService(rackRepo, zoneRepo, logger)
	locationService := application.NewLocationService(locationRepo, rackRepo, zoneRepo, warehouseRepo, stock, logger)
	movementService := application.NewMovementService(movementRepo, logger)
	checkService := application.NewInventoryCheckService(checkRepo, logger)
	transferService := application.NewTransferService(transferRepo, warehouseRepo, logger)

	warehouseHandler := httphandler.NewWarehouseHandler(warehouseService, logger)
	zoneHandler := httphandler.NewZoneHandler(zoneService, logger)
	rackHandler := httphandler.NewRackHandler(rackService, logger)
	locationHandler := httphandler.NewLocationHandler(locationService, logger)
	movementHandler := httphandler.NewMovementHandler(movementService, logger)
	checkHandler := httphandler.NewInventoryCheckHandler(checkService, logger)
	transferHandler := httphandler.NewTransferHandler(transferService, logger)

	healthHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	})
	noopMiddleware := func(next http.Handler) http.Handler { return next }

	router := httphandler.NewRouter(
		warehouseHandler,
		zoneHandler,
		rackHandler,
		locationHandler,
		movementHandler,
		checkHandler,
		transferHandler,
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
		router:        router,
		warehouseRepo: warehouseRepo,
		zoneRepo:      zoneRepo,
		rackRepo:      rackRepo,
		locationRepo:  locationRepo,
		movementRepo:  movementRepo,
		checkRepo:     checkRepo,
		transferRepo:  transferRepo,
		stock:         stock,
		tenantID:      tenantID,
		userID:        userID,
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

func (h *testHarness) seedWarehouse(name string) *domain.Warehouse {
	w := &domain.Warehouse{
		ID:        uuid.New(),
		TenantID:  h.tenantID,
		Name:      name,
		Code:      "WH-01",
		Address:   "Musterstrasse 1",
		IsActive:  true,
		CreatedAt: time.Now(),
	}
	h.warehouseRepo.warehouses[w.ID] = w
	return w
}

func (h *testHarness) seedZone(warehouseID uuid.UUID, name string) *domain.Zone {
	z := &domain.Zone{
		ID:          uuid.New(),
		WarehouseID: warehouseID,
		TenantID:    h.tenantID,
		Name:        name,
		Code:        "Z-01",
		CreatedAt:   time.Now(),
	}
	h.zoneRepo.zones[z.ID] = z
	return z
}

func (h *testHarness) seedLocation(code string) *domain.StockLocation {
	l := &domain.StockLocation{
		ID:        uuid.New(),
		TenantID:  h.tenantID,
		Code:      code,
		Barcode:   "BC-" + code,
		IsActive:  true,
		Enabled:   true,
		CreatedAt: time.Now(),
	}
	h.locationRepo.locations[l.ID] = l
	return l
}

func (h *testHarness) seedCheck() *domain.InventoryCheck {
	c := &domain.InventoryCheck{
		ID:        uuid.New(),
		TenantID:  h.tenantID,
		Status:    domain.CheckStatusInProgress,
		StartedBy: &h.userID,
		StartedAt: time.Now(),
	}
	h.checkRepo.checks[c.ID] = c
	return c
}

// ===========================================================================
// Warehouse endpoint tests
// ===========================================================================

func TestWarehouse_List_Success(t *testing.T) {
	h := newTestHarness()
	h.seedWarehouse("Hauptlager")

	req := testutil.NewJSONRequest("GET", "/api/v1/warehouses", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Hauptlager")
}

func TestWarehouse_List_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/warehouses", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestWarehouse_Get_Success(t *testing.T) {
	h := newTestHarness()
	wh := h.seedWarehouse("Hauptlager")

	req := testutil.NewJSONRequest("GET", "/api/v1/warehouses/"+wh.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Hauptlager")
}

func TestWarehouse_Get_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/warehouses/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestWarehouse_Get_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/warehouses/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestWarehouse_Create_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/warehouses", map[string]any{
		"name":    "Nebenlager",
		"code":    "WH-02",
		"address": "Teststrasse 5",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Nebenlager")
}

func TestWarehouse_Create_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/warehouses", map[string]any{
		"code": "WH-02",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestWarehouse_Create_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/warehouses", map[string]any{
		"name": "Test",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ===========================================================================
// Zone endpoint tests
// ===========================================================================

func TestZone_List_Success(t *testing.T) {
	h := newTestHarness()
	wh := h.seedWarehouse("Hauptlager")
	h.seedZone(wh.ID, "Zone A")

	req := testutil.NewJSONRequest("GET", "/api/v1/zones", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Zone A")
}

func TestZone_Create_Success(t *testing.T) {
	h := newTestHarness()
	wh := h.seedWarehouse("Hauptlager")

	req := testutil.NewJSONRequest("POST", "/api/v1/zones", map[string]any{
		"warehouse_id":       wh.ID.String(),
		"name":               "Zone B",
		"code":               "Z-02",
		"climate_controlled": true,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Zone B")
}

func TestZone_Create_MissingName(t *testing.T) {
	h := newTestHarness()
	wh := h.seedWarehouse("Hauptlager")

	req := testutil.NewJSONRequest("POST", "/api/v1/zones", map[string]any{
		"warehouse_id": wh.ID.String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestZone_Update_Success(t *testing.T) {
	h := newTestHarness()
	wh := h.seedWarehouse("Hauptlager")
	zone := h.seedZone(wh.ID, "Zone A")

	req := testutil.NewJSONRequest("PUT", "/api/v1/zones/"+zone.ID.String(), map[string]any{
		"name": "Zone A Updated",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Zone A Updated")
}

func TestZone_Update_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/zones/"+uuid.New().String(), map[string]any{
		"name": "Nope",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ===========================================================================
// Rack endpoint tests
// ===========================================================================

func TestRack_List_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/racks", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestRack_Create_Success(t *testing.T) {
	h := newTestHarness()
	wh := h.seedWarehouse("Hauptlager")
	zone := h.seedZone(wh.ID, "Zone A")

	req := testutil.NewJSONRequest("POST", "/api/v1/racks", map[string]any{
		"zone_id":        zone.ID.String(),
		"name":           "Rack 1",
		"code":           "R-01",
		"levels":         5,
		"bays_per_level": 8,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Rack 1")
}

func TestRack_Create_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/racks", map[string]any{
		"zone_id": uuid.New().String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ===========================================================================
// Location endpoint tests
// ===========================================================================

func TestLocation_List_Success(t *testing.T) {
	h := newTestHarness()
	h.seedLocation("LOC-01")

	req := testutil.NewJSONRequest("GET", "/api/v1/locations", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "LOC-01")
}

func TestLocation_Get_Success(t *testing.T) {
	h := newTestHarness()
	loc := h.seedLocation("LOC-01")

	req := testutil.NewJSONRequest("GET", "/api/v1/locations/"+loc.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "LOC-01")
}

func TestLocation_Get_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/locations/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestLocation_Create_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/locations", map[string]any{
		"code":    "LOC-02",
		"barcode": "BC-LOC-02",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "LOC-02")
}

func TestLocation_Create_MissingCode(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/locations", map[string]any{
		"barcode": "BC-X",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestLocation_Update_Success(t *testing.T) {
	h := newTestHarness()
	loc := h.seedLocation("LOC-01")
	req := testutil.NewJSONRequest("PUT", "/api/v1/locations/"+loc.ID.String(), map[string]any{
		"code": " LOC-NEU ", "is_active": false,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, `"code":"LOC-NEU"`)
	testutil.AssertBodyContains(t, w, `"is_active":false`)
}

func TestLocation_Update_RejectsEmptyBodyAndForeignTenant(t *testing.T) {
	h := newTestHarness()
	loc := h.seedLocation("LOC-01")
	for _, id := range []uuid.UUID{loc.ID, uuid.New()} {
		req := testutil.NewJSONRequest("PUT", "/api/v1/locations/"+id.String(), map[string]any{})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		want := 400
		if id != loc.ID {
			want = 400
		}
		testutil.AssertStatus(t, h.do(req), want)
	}
	otherTenant := uuid.New()
	loc.TenantID = otherTenant
	req := testutil.NewJSONRequest("PUT", "/api/v1/locations/"+loc.ID.String(), map[string]any{"code": "NOPE"})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(req), 404)
}

// ===========================================================================
// Movement endpoint tests
// ===========================================================================

func TestMovement_List_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/movements", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestMovement_Create_Success(t *testing.T) {
	h := newTestHarness()
	equipID := uuid.New()

	req := testutil.NewJSONRequest("POST", "/api/v1/movements", map[string]any{
		"equipment_id": equipID.String(),
		"quantity":     5,
		"reason":       "Umzug",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
	testutil.AssertBodyContains(t, w, "LOCATION_STOCK_WORKFLOW_REQUIRED")
}

func TestMovement_Create_MissingEquipmentID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/movements", map[string]any{
		"quantity": 1,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestMovement_Create_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/movements", map[string]any{
		"equipment_id": uuid.New().String(),
		"quantity":     1,
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ===========================================================================
// Inventory Check endpoint tests
// ===========================================================================

func TestInventoryCheck_List_Success(t *testing.T) {
	h := newTestHarness()
	h.seedCheck()

	req := testutil.NewJSONRequest("GET", "/api/v1/inventory-checks", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestInventoryCheck_CreateRequiresQuantitativeWorkflow(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/inventory-checks", map[string]any{
		"notes": "Quartalscheck",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
	testutil.AssertBodyContains(t, w, "QUANTITATIVE_COUNT_REQUIRED")
	if len(h.checkRepo.checks) != 0 {
		t.Fatal("legacy write created an unverified inventory check")
	}
}

func TestInventoryCheck_CompleteCannotClaimStockReconciliation(t *testing.T) {
	h := newTestHarness()
	check := h.seedCheck()

	req := testutil.NewJSONRequest("PATCH", "/api/v1/inventory-checks/"+check.ID.String()+"/complete", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
	testutil.AssertBodyContains(t, w, "QUANTITATIVE_COUNT_REQUIRED")
	if check.Status != domain.CheckStatusInProgress || check.CompletedAt != nil {
		t.Fatal("legacy write changed historical check state")
	}
}

func TestInventoryCheck_CompleteUnknownRequiresQuantitativeWorkflow(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PATCH", "/api/v1/inventory-checks/"+uuid.New().String()+"/complete", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestInventoryCheck_ScanItemCannotInventCountMeasurements(t *testing.T) {
	h := newTestHarness()
	check := h.seedCheck()
	equipID := uuid.New()

	req := testutil.NewJSONRequest("POST", "/api/v1/inventory-checks/"+check.ID.String()+"/scan", map[string]any{
		"equipment_id": equipID.String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
	if len(h.checkRepo.items[check.ID]) != 0 {
		t.Fatal("legacy scan added an unverified measurement")
	}
}

func TestInventoryCheck_ScanItem_MissingEquipmentID(t *testing.T) {
	h := newTestHarness()
	check := h.seedCheck()

	req := testutil.NewJSONRequest("POST", "/api/v1/inventory-checks/"+check.ID.String()+"/scan", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestInventoryCheck_GetResult_Success(t *testing.T) {
	h := newTestHarness()
	check := h.seedCheck()

	req := testutil.NewJSONRequest("GET", "/api/v1/inventory-checks/"+check.ID.String()+"/result", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "check")
}

func TestInventoryCheck_GetResult_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/inventory-checks/"+uuid.New().String()+"/result", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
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
