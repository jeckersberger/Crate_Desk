package httphandler_test

import (
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
	"testing"
)

func TestCatalogRejectsParentsFromAnotherTenant(t *testing.T) {
	h := newTestHarness()
	w := h.seedWarehouse("foreign")
	z := h.seedZone(w.ID, "foreign zone")
	w.TenantID, z.TenantID = uuid.New(), uuid.New()
	rack := &domain.Rack{ID: uuid.New(), ZoneID: z.ID, TenantID: z.TenantID}
	h.rackRepo.racks[rack.ID] = rack
	for _, tc := range []struct {
		path string
		body map[string]any
	}{
		{"zones", map[string]any{"name": "zone", "warehouse_id": w.ID}},
		{"racks", map[string]any{"name": "rack", "zone_id": z.ID}},
		{"locations", map[string]any{"code": "slot", "zone_id": z.ID}},
		{"locations", map[string]any{"code": "slot", "rack_id": rack.ID}},
	} {
		req := testutil.NewJSONRequest("POST", "/api/v1/"+tc.path, tc.body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), 404)
	}
	if len(h.locationRepo.locations) != 0 {
		t.Fatal("foreign parent was persisted")
	}
}

func TestLocationsValidateHierarchyAndExposeAuthoritativeCatalogFields(t *testing.T) {
	h := newTestHarness()
	w := h.seedWarehouse("main")
	z := h.seedZone(w.ID, "zone")
	other := h.seedZone(w.ID, "other")
	rack := &domain.Rack{ID: uuid.New(), ZoneID: z.ID, TenantID: h.tenantID}
	h.rackRepo.racks[rack.ID] = rack
	for _, body := range []map[string]any{
		{"code": " ", "barcode": "ok"},
		{"code": "slot", "barcode": "bad\x00barcode"},
		{"code": "slot", "rack_id": rack.ID, "zone_id": other.ID},
		{"code": "slot", "zone_id": uuid.Nil},
	} {
		req := testutil.NewJSONRequest("POST", "/api/v1/locations", body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), 400)
	}
	for _, body := range []map[string]any{{"code": "standalone"}, {"code": "rack-slot", "rack_id": rack.ID}} {
		req := testutil.NewJSONRequest("POST", "/api/v1/locations", body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		response := h.do(req)
		testutil.AssertStatus(t, response, 201)
		testutil.AssertBodyContains(t, response, `"is_active":true`)
		testutil.AssertBodyContains(t, response, h.tenantID.String())
	}
	for _, loc := range h.locationRepo.locations {
		if loc.RackID != nil && (loc.ZoneID == nil || *loc.ZoneID != z.ID) {
			t.Fatal("rack's zone was not resolved")
		}
		loc.IsActive = false
		req := testutil.NewJSONRequest("GET", "/api/v1/locations/"+loc.ID.String(), nil)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		response := h.do(req)
		testutil.AssertStatus(t, response, 200)
		testutil.AssertBodyContains(t, response, `"is_active":false`)
	}
}

func TestLegacyTransferCompletionCannotClaimStockMoved(t *testing.T) {
	h := newTestHarness()
	transfer := &domain.WarehouseTransfer{ID: uuid.New(), TenantID: h.tenantID, Status: domain.TransferStatusPlanned}
	h.transferRepo.transfers[transfer.ID] = transfer
	req := testutil.NewJSONRequest("PUT", "/api/v1/warehouse/transfers/"+transfer.ID.String()+"/complete", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	response := h.do(req)
	testutil.AssertStatus(t, response, 409)
	testutil.AssertBodyContains(t, response, "STOCK_TRANSFER_REQUIRED")
	if transfer.Status != domain.TransferStatusPlanned {
		t.Fatal("transfer marked complete without stock acceptance")
	}
}
