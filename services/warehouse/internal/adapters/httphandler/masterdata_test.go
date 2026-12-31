package httphandler_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

func (h *testHarness) send(t *testing.T, role, method, path string, body any, status int) string {
	t.Helper()
	req := testutil.NewJSONRequest(method, path, body)
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(h.userID, h.tenantID, "a@example.test", role))
	res := h.do(req)
	testutil.AssertStatus(t, res, status)
	return res.Body.String()
}

func TestExternalWarehouseWithContact(t *testing.T) {
	h := newTestHarness()
	h.send(t, "manager", "POST", "/api/v1/warehouses", map[string]any{"name": " Außenlager Nord ", "kind": "external", "contact_name": "Test Person", "contact_email": "lager@example.test"}, 201)
	for id, w := range h.warehouseRepo.warehouses {
		if w.Name != "Außenlager Nord" || w.Kind != domain.WarehouseKindExternal || w.ContactName != "Test Person" {
			t.Fatalf("%+v", w)
		}
		path := "/api/v1/warehouses/" + id.String()
		h.send(t, "manager", "PUT", path, map[string]any{"contact_phone": "0123"}, 200)
		if got := h.warehouseRepo.warehouses[id]; got.ContactPhone != "0123" || got.ContactName != "Test Person" {
			t.Fatalf("other fields were lost: %+v", got)
		}
		h.send(t, "user", "PUT", path, map[string]any{"name": "X"}, 403)
		h.send(t, "viewer", "PUT", path, map[string]any{"name": "X"}, 403)
		for _, body := range []map[string]any{{"name": " "}, {"kind": "moon"}, {"contact_email": "no mail"}} {
			h.send(t, "admin", "PUT", path, body, 400)
		}
	}
	w := h.seedWarehouse("default")
	w.Kind = ""
	h.send(t, "admin", "PUT", "/api/v1/warehouses/"+w.ID.String(), map[string]any{"name": "Neu"}, 200)
	if h.warehouseRepo.warehouses[w.ID].Kind != domain.WarehouseKindMain {
		t.Fatal("kind must default to the main warehouse")
	}
}

func TestStockKeepsPlacesAndWarehousesOpen(t *testing.T) {
	h := newTestHarness()
	w := h.seedWarehouse("Lager")
	loc := h.seedLocation("A-01")
	loc.WarehouseID = &w.ID
	off := map[string]any{"is_active": false}
	for _, path := range []string{"/api/v1/locations/" + loc.ID.String(), "/api/v1/warehouses/" + w.ID.String()} {
		h.stock.err, h.stock.found = nil, domain.PlaceStock{Articles: 2, Quantity: 7}
		if body := h.send(t, "manager", "PUT", path, off, 409); !strings.Contains(body, "7 Stück von 2 Artikeln") || !strings.Contains(body, "PLACE_NOT_EMPTY") {
			t.Fatal(body)
		}
		if h.stock.authorization == "" {
			t.Fatal("the caller's token must be forwarded")
		}
		h.stock.found = domain.PlaceStock{Arriving: 3}
		if body := h.send(t, "manager", "PUT", path, off, 409); !strings.Contains(body, "unterwegs") {
			t.Fatal(body)
		}
		h.stock.err = errors.New("down")
		h.send(t, "manager", "PUT", path, off, 503)
	}
	if !h.locationRepo.locations[loc.ID].Enabled || !h.warehouseRepo.warehouses[w.ID].IsActive {
		t.Fatal("a refused step must change nothing")
	}
	// Renaming needs no stock check.
	h.send(t, "manager", "PUT", "/api/v1/locations/"+loc.ID.String(), map[string]any{"code": "A-02"}, 200)
	h.stock.err, h.stock.found = nil, domain.PlaceStock{}
	h.send(t, "manager", "PUT", "/api/v1/warehouses/"+w.ID.String(), off, 200)
	h.send(t, "manager", "PUT", "/api/v1/locations/"+loc.ID.String(), off, 200)
	h.send(t, "manager", "PUT", "/api/v1/locations/"+loc.ID.String(), map[string]any{"is_active": true}, 409)
}

func TestPlacesMoveWithinTheTree(t *testing.T) {
	h := newTestHarness()
	main, north := h.seedWarehouse("Haupt"), h.seedWarehouse("Nord")
	zone := h.seedZone(main.ID, "Halle 1")
	rack := &domain.Rack{ID: uuid.New(), ZoneID: zone.ID, TenantID: h.tenantID, Name: "R1", Levels: 2, BaysPerLevel: 2}
	h.rackRepo.racks[rack.ID] = rack
	loc := h.seedLocation("A-01")
	path := "/api/v1/locations/" + loc.ID.String()
	h.stock.found = domain.PlaceStock{Articles: 1, Quantity: 1}

	// A place without a building may be sorted in although stock lies on it.
	h.send(t, "manager", "PUT", path, map[string]any{"placement": map[string]any{"rack_id": rack.ID}}, 200)
	got := h.locationRepo.locations[loc.ID]
	if got.ZoneID == nil || *got.ZoneID != zone.ID || got.WarehouseID == nil || *got.WarehouseID != main.ID {
		t.Fatalf("parents not resolved: %+v", got)
	}
	h.send(t, "manager", "PUT", path, map[string]any{"placement": map[string]any{"warehouse_id": main.ID}}, 200)
	if h.locationRepo.locations[loc.ID].RackID != nil {
		t.Fatal("placement must replace the old rack")
	}
	h.send(t, "manager", "PUT", path, map[string]any{"placement": map[string]any{"warehouse_id": north.ID}}, 409)
	h.send(t, "manager", "PUT", path, map[string]any{"placement": map[string]any{"warehouse_id": north.ID, "zone_id": zone.ID}}, 400)
	h.stock.found = domain.PlaceStock{}
	h.send(t, "manager", "PUT", path, map[string]any{"placement": map[string]any{"warehouse_id": north.ID}}, 200)
	h.send(t, "manager", "POST", "/api/v1/locations", map[string]any{"code": "N-01", "warehouse_id": north.ID}, 201)

	h.send(t, "manager", "PUT", "/api/v1/racks/"+rack.ID.String(), map[string]any{"name": "Regal 7", "levels": 5}, 200)
	if r := h.rackRepo.racks[rack.ID]; r.Name != "Regal 7" || r.Levels != 5 || r.BaysPerLevel != 2 {
		t.Fatalf("%+v", r)
	}
	h.send(t, "manager", "PUT", "/api/v1/racks/"+rack.ID.String(), map[string]any{"levels": 0}, 400)
	h.send(t, "user", "PUT", "/api/v1/racks/"+rack.ID.String(), map[string]any{"name": "X"}, 403)
}

func TestMasterdataStaysInTheTenant(t *testing.T) {
	h := newTestHarness()
	w, loc := h.seedWarehouse("fremd"), h.seedLocation("F-01")
	rack := &domain.Rack{ID: uuid.New(), TenantID: h.tenantID}
	h.rackRepo.racks[rack.ID] = rack
	h.tenantID = uuid.New()
	h.send(t, "admin", "PUT", "/api/v1/warehouses/"+w.ID.String(), map[string]any{"name": "X"}, 404)
	h.send(t, "admin", "PUT", "/api/v1/locations/"+loc.ID.String(), map[string]any{"code": "X"}, 404)
	h.send(t, "admin", "PUT", "/api/v1/racks/"+rack.ID.String(), map[string]any{"name": "X"}, 404)
	h.send(t, "admin", "POST", "/api/v1/locations", map[string]any{"code": "X", "warehouse_id": w.ID}, 404)
	if body := h.send(t, "viewer", "GET", "/api/v1/locations/directory", nil, 200); strings.Contains(body, "F-01") || !strings.Contains(body, "[]") {
		t.Fatal(body)
	}
}
