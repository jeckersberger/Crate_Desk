package httphandler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type stockListStub struct {
	tenant  uuid.UUID
	filter  domain.StockListFilter
	places  []domain.StockPlace
	minimum int
	asked   []uuid.UUID
}

func (s *stockListStub) SyncPlaces(_ context.Context, _ uuid.UUID, places []domain.StockPlace) error {
	s.places = places
	return nil
}
func (s *stockListStub) ListStock(_ context.Context, tenant uuid.UUID, f domain.StockListFilter) ([]domain.StockListItem, int64, error) {
	s.tenant, s.filter = tenant, f
	return []domain.StockListItem{{Name: "Lampe"}}, 41, nil
}
func (s *stockListStub) StockMovements(context.Context, uuid.UUID, uuid.UUID, int, int) ([]domain.StockMovement, int64, error) {
	return []domain.StockMovement{}, 0, nil
}
func (s *stockListStub) SetWarehouseMinimum(_ context.Context, _, _, _ uuid.UUID, minimum int) error {
	s.minimum = minimum
	return nil
}
func (s *stockListStub) PlaceStock(_ context.Context, _ uuid.UUID, places []uuid.UUID) (domain.PlaceStock, error) {
	s.asked = places
	return domain.PlaceStock{Articles: 1, Quantity: 2}, nil
}

func stockListRouter(t *testing.T, warehouse http.HandlerFunc) (*stockListStub, http.Handler) {
	t.Helper()
	server := httptest.NewServer(warehouse)
	t.Cleanup(server.Close)
	store := &stockListStub{}
	r := chi.NewRouter()
	registerStockList(r, store, NewRentalHandler(nil, "", server.URL))
	return store, r
}

func TestStockListForAllRolesWithoutPrices(t *testing.T) {
	place, warehouse := uuid.New(), uuid.New()
	calls := 0
	store, router := stockListRouter(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/locations/directory" || r.Header.Get("Authorization") != "Bearer session" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []domain.StockPlace{{LocationID: place, Code: "A-01", WarehouseID: &warehouse, WarehouseName: "Hauptlager"}}})
	})
	tenant := uuid.New()
	for _, role := range []string{"viewer", "user", "manager", "admin"} {
		req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/equipment/stock-list?search=lam&low=true&kind=consumable&sort=in_stock&dir=desc&page=2&per_page=10&warehouse_id="+warehouse.String(), nil)
		req.Header.Set("Authorization", "Bearer session")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, testutil.InjectClaims(req, uuid.New(), tenant, "a@example.test", role))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"total":41`) || strings.Contains(w.Body.String(), "price") {
			t.Fatalf("%s: %d %s", role, w.Code, w.Body)
		}
	}
	f := store.filter
	if store.tenant != tenant || f.Search != "lam" || !f.Low || f.Kind != "consumable" || f.Sort != "in_stock" || !f.Descending || f.Page != 2 || f.PerPage != 10 || *f.WarehouseID != warehouse {
		t.Fatalf("%+v", f)
	}
	if len(store.places) != 1 || calls != 1 {
		t.Fatalf("places %v after %d calls", store.places, calls)
	}
}

func TestStockListSurvivesWarehouseOutageAndRejectsNonsense(t *testing.T) {
	store, router := stockListRouter(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	get := func(query string) int {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, testutil.InjectClaims(testutil.NewJSONRequest(http.MethodGet, "/api/v1/equipment/stock-list"+query, nil), uuid.New(), uuid.New(), "a@example.test", "user"))
		return w.Code
	}
	if code := get(""); code != http.StatusOK || store.places != nil {
		t.Fatalf("outage: %d", code)
	}
	for _, query := range []string{"?sort=purchase_price", "?kind=gift", "?category_id=x", "?warehouse_id=1", "?search=" + strings.Repeat("a", 201)} {
		if code := get(query); code != http.StatusBadRequest {
			t.Errorf("%s: %d", query, code)
		}
	}
}

func TestWarehouseMinimumOnlyForManagers(t *testing.T) {
	store, router := stockListRouter(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"data":[]}`)) })
	put := func(role string, body any) int {
		w := httptest.NewRecorder()
		req := testutil.NewJSONRequest(http.MethodPut, "/api/v1/equipment/"+uuid.NewString()+"/warehouse-minimums/"+uuid.NewString(), body)
		router.ServeHTTP(w, testutil.InjectClaims(req, uuid.New(), uuid.New(), "a@example.test", role))
		return w.Code
	}
	for role, want := range map[string]int{"viewer": 403, "user": 403, "manager": 204, "admin": 204} {
		if code := put(role, map[string]int{"minimum_stock": 7}); code != want {
			t.Errorf("%s: %d", role, code)
		}
	}
	if code := put("admin", map[string]int{}); code != http.StatusBadRequest || store.minimum != 7 {
		t.Fatalf("missing value: %d", code)
	}
	w := httptest.NewRecorder()
	place := uuid.New()
	router.ServeHTTP(w, testutil.InjectClaims(testutil.NewJSONRequest(http.MethodPost, "/api/v1/equipment/place-stock", map[string]any{"location_ids": []uuid.UUID{place}}), uuid.New(), uuid.New(), "a@example.test", "manager"))
	if w.Code != http.StatusOK || len(store.asked) != 1 || store.asked[0] != place {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
