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
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ---------------------------------------------------------------------------
// Test harness
// ---------------------------------------------------------------------------

type testHarness struct {
	router           *chi.Mux
	equipmentRepo    *mockEquipmentRepo
	historyRepo      *mockHistoryRepo
	categoryRepo     *mockCategoryRepo
	typeRepo         *mockEquipmentTypeRepo
	flightcaseRepo   *mockFlightcaseRepo
	availabilityRepo *mockAvailabilityRepo
	priceRuleRepo    *mockPriceRuleRepo
	tenantID         uuid.UUID
	adminID          uuid.UUID
	managerID        uuid.UUID
	viewerID         uuid.UUID
}

func newTestHarness() *testHarness {
	logger := zerolog.New(os.Stderr).Level(zerolog.Disabled)

	equipmentRepo := newMockEquipmentRepo()
	historyRepo := newMockHistoryRepo()
	categoryRepo := newMockCategoryRepo()
	typeRepo := newMockEquipmentTypeRepo()
	flightcaseRepo := newMockFlightcaseRepo()
	availabilityRepo := newMockAvailabilityRepo()
	priceRuleRepo := newMockPriceRuleRepo()
	priceRuleRepo.equipment = equipmentRepo

	equipmentService := application.NewEquipmentService(equipmentRepo, historyRepo, logger)
	categoryService := application.NewCategoryService(categoryRepo, logger)
	typeService := application.NewEquipmentTypeService(typeRepo, equipmentRepo, logger)
	flightcaseService := application.NewFlightcaseService(flightcaseRepo, logger)
	bundleRepo := newMockBundleRepo()
	bundleService := application.NewBundleService(bundleRepo, logger)
	pricingService := application.NewPricingService(priceRuleRepo, mockCustomers{}, logger)
	availabilityService := application.NewAvailabilityService(equipmentRepo, availabilityRepo, logger)

	equipmentHandler := httphandler.NewEquipmentHandler(equipmentService, logger)
	categoryHandler := httphandler.NewCategoryHandler(categoryService, logger)
	typeHandler := httphandler.NewEquipmentTypeHandler(typeService, logger)
	flightcaseHandler := httphandler.NewFlightcaseHandler(flightcaseService, logger)
	bundleHandler := httphandler.NewBundleHandler(bundleService, logger)
	pricingHandler := httphandler.NewPricingHandler(pricingService, logger)
	availabilityHandler := httphandler.NewAvailabilityHandler(availabilityService, logger)
	scanResolveHandler := httphandler.NewScanResolveHandler(equipmentService, logger)

	healthHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	noopMiddleware := func(next http.Handler) http.Handler { return next }

	router := httphandler.NewRouter(
		equipmentHandler,
		categoryHandler,
		typeHandler,
		flightcaseHandler,
		bundleHandler,
		pricingHandler,
		availabilityHandler,
		scanResolveHandler,
		healthHandler,
		healthHandler,
		testutil.TestJWTMiddleware(),
		noopMiddleware, // CORS
		noopMiddleware, // Recovery
		noopMiddleware, // RequestID
	)

	tenantID := uuid.New()
	adminID := uuid.New()
	managerID := uuid.New()
	viewerID := uuid.New()

	return &testHarness{
		router:           router,
		equipmentRepo:    equipmentRepo,
		historyRepo:      historyRepo,
		categoryRepo:     categoryRepo,
		typeRepo:         typeRepo,
		flightcaseRepo:   flightcaseRepo,
		availabilityRepo: availabilityRepo,
		priceRuleRepo:    priceRuleRepo,
		tenantID:         tenantID,
		adminID:          adminID,
		managerID:        managerID,
		viewerID:         viewerID,
	}
}

// do executes a request against the test router and returns the recorder.
func (h *testHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// adminToken returns a JWT for the admin role.
func (h *testHarness) adminToken() string {
	return testutil.MakeTestToken(h.adminID, h.tenantID, "admin@test.de", "admin")
}

// managerToken returns a JWT for the manager role.
func (h *testHarness) managerToken() string {
	return testutil.MakeTestToken(h.managerID, h.tenantID, "manager@test.de", "manager")
}

// viewerToken returns a JWT for the viewer role (no write permissions).
func (h *testHarness) viewerToken() string {
	return testutil.MakeTestToken(h.viewerID, h.tenantID, "viewer@test.de", "viewer")
}

// seedEquipment creates a test equipment item in the mock repo.
func (h *testHarness) seedEquipment(id uuid.UUID, name string) *domain.Equipment {
	now := time.Now()
	eq := &domain.Equipment{
		ID:                id,
		TenantID:          h.tenantID,
		Name:              name,
		Status:            domain.StatusAvailable,
		Condition:         domain.ConditionOperational,
		QuantityTotal:     5,
		QuantityAvailable: 5,
		RentalPriceDay:    5000,
		RentalPriceWeek:   25000,
		Barcode:           "BC-" + id.String()[:8],
		SerialNumber:      "SN-" + id.String()[:8],
		IsActive:          true,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	h.equipmentRepo.items[id] = eq
	return eq
}

// seedCategory creates a test category in the mock repo.
func (h *testHarness) seedCategory(id uuid.UUID, name string) *domain.Category {
	now := time.Now()
	cat := &domain.Category{
		ID:        id,
		TenantID:  h.tenantID,
		Name:      name,
		CreatedAt: now,
		UpdatedAt: now,
	}
	h.categoryRepo.items[id] = cat
	return cat
}

// seedEquipmentType creates a test equipment type in the mock repo.
func (h *testHarness) seedEquipmentType(id uuid.UUID, name string) *domain.EquipmentType {
	now := time.Now()
	et := &domain.EquipmentType{
		ID:                      id,
		TenantID:                h.tenantID,
		Name:                    name,
		DefaultRentalPriceDay:   5000,
		DefaultRentalPriceWeek:  25000,
		DefaultReplacementValue: 100000,
		IsActive:                true,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	h.typeRepo.items[id] = et
	return et
}

// seedFlightcase creates a test flightcase in the mock repo.
func (h *testHarness) seedFlightcase(id uuid.UUID, name string) *domain.Flightcase {
	now := time.Now()
	fc := &domain.Flightcase{
		ID:        id,
		TenantID:  h.tenantID,
		Name:      name,
		Barcode:   "FC-" + id.String()[:8],
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	h.flightcaseRepo.cases[id] = fc
	return fc
}

// seedPriceRule creates a test price rule in the mock repo.
func (h *testHarness) seedPriceRule(id uuid.UUID, basePriceDay int64) *domain.PriceRule {
	now, equipmentID := time.Now(), uuid.New()
	rule := &domain.PriceRule{
		ID:           id,
		TenantID:     h.tenantID,
		EquipmentID:  &equipmentID,
		BasePriceDay: basePriceDay,
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	h.priceRuleRepo.rules[id] = rule
	return rule
}

// ---------------------------------------------------------------------------
// Health endpoint
// ---------------------------------------------------------------------------

func TestHealth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/health", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
}

func TestLivez(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/livez", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
}
