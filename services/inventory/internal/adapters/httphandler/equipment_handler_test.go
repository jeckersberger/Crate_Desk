package httphandler_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

// ---------------------------------------------------------------------------
// Equipment — List
// ---------------------------------------------------------------------------

func TestEquipmentList_Success(t *testing.T) {
	h := newTestHarness()
	h.seedEquipment(uuid.New(), "Beamer A")
	h.seedEquipment(uuid.New(), "Beamer B")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Beamer A")
}

func TestEquipmentList_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestEquipmentList_FilterByStatus(t *testing.T) {
	h := newTestHarness()
	h.seedEquipment(uuid.New(), "Active Item")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment?status=available", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Active Item")
}

func TestEquipmentList_InvalidCategoryID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment?category_id=not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// Equipment — Search
// ---------------------------------------------------------------------------

func TestEquipmentSearch_Success(t *testing.T) {
	h := newTestHarness()
	h.seedEquipment(uuid.New(), "PA Speaker")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/search?q=speaker", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestEquipmentSearch_MissingQuery(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/search", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestEquipmentSearch_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/search?q=test", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// Equipment — Get
// ---------------------------------------------------------------------------

func TestEquipmentGet_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Mixer X32")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Mixer X32")
}

func TestPurchasePriceOnlyForManagers(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Mixer X32").PurchasePrice = 123456
	for _, path := range []string{"/api/v1/equipment/" + id.String(), "/api/v1/equipment"} {
		for token, visible := range map[string]bool{h.viewerToken(): false, h.managerToken(): true} {
			h.equipmentRepo.items[id].PurchasePrice = 123456
			req := testutil.NewJSONRequest("GET", path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := h.do(req)
			testutil.AssertStatus(t, w, 200)
			testutil.AssertBodyContains(t, w, "Mixer X32")
			if strings.Contains(w.Body.String(), "123456") != visible {
				t.Fatalf("%s: Kaufpreis sichtbar soll %v sein: %s", path, visible, w.Body.String())
			}
		}
	}
}

func TestEquipmentGet_NotFound(t *testing.T) {
	h := newTestHarness()
	randomID := uuid.New()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+randomID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestEquipmentGet_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestEquipmentGet_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+uuid.New().String(), nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// Equipment — Create
// ---------------------------------------------------------------------------

func TestEquipmentCreate_LegacyRouteConflicts(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment", map[string]any{
		"name":             "LED Panel",
		"quantity_total":   2,
		"rental_price_day": 3000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentCreate_ManagerLegacyRouteConflicts(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment", map[string]any{
		"name":             "Cable 10m",
		"quantity_total":   10,
		"rental_price_day": 500,
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentCreate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment", map[string]any{
		"name":             "Cable 10m",
		"quantity_total":   10,
		"rental_price_day": 500,
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestEquipmentCreate_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment", map[string]any{
		"quantity_total": 1,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentCreate_LegacyRouteRejectsBeforeDecode(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	req.Header.Set("Content-Type", "application/json")
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentCreate_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment", map[string]any{
		"name": "Test",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// Equipment — Update
// ---------------------------------------------------------------------------

func TestEquipmentUpdate_LegacyRouteConflicts(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Old Name")

	req := testutil.NewJSONRequest("PUT", "/api/v1/equipment/"+id.String(), map[string]any{
		"name": "New Name",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentUpdate_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/equipment/"+uuid.New().String(), map[string]any{
		"name": "Whatever",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentUpdate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Something")

	req := testutil.NewJSONRequest("PUT", "/api/v1/equipment/"+id.String(), map[string]any{
		"name": "Updated",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

// ---------------------------------------------------------------------------
// Equipment — Delete
// ---------------------------------------------------------------------------

func TestEquipmentDelete_AdminAllowed(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "To Delete")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/equipment/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestEquipmentDelete_ManagerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "No Delete")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/equipment/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestEquipmentDelete_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/equipment/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ---------------------------------------------------------------------------
// Equipment — UpdateStatus
// ---------------------------------------------------------------------------

func TestEquipmentUpdateStatus_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Status Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/status", map[string]any{
		"status": "reserved",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestEquipmentUpdateStatus_InvalidStatus(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Status Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/status", map[string]any{
		"status": "bogus",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestEquipmentUpdateStatus_EmptyStatus(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Status Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/status", map[string]any{
		"status": "",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestEquipmentUpdateStatus_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Status Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/status", map[string]any{
		"status": "reserved",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

// ---------------------------------------------------------------------------
// Equipment — UpdateCondition
// ---------------------------------------------------------------------------

func TestEquipmentUpdateCondition_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Condition Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/condition", map[string]any{
		"condition": "damaged",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestEquipmentUpdateCondition_InvalidCondition(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Condition Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/condition", map[string]any{
		"condition": "bogus",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestEquipmentUpdateCondition_EmptyCondition(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Condition Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/condition", map[string]any{
		"condition": "",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// Equipment — AssignRFID
// ---------------------------------------------------------------------------

func TestEquipmentAssignRFID_LegacyRouteConflicts(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "RFID Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/rfid", map[string]any{
		"rfid_tag": "RFID-001",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentAssignRFID_EmptyTag(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "RFID Item")

	req := testutil.NewJSONRequest("PATCH", "/api/v1/equipment/"+id.String()+"/rfid", map[string]any{
		"rfid_tag": "",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

// ---------------------------------------------------------------------------
// Equipment — GetHistory
// ---------------------------------------------------------------------------

func TestEquipmentGetHistory_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "History Item")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+id.String()+"/history", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestEquipmentGetHistory_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/bad-uuid/history", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// Equipment — LookupBarcode
// ---------------------------------------------------------------------------

func TestEquipmentLookupBarcode_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	eq := h.seedEquipment(id, "Barcode Item")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/lookup/barcode/"+eq.Barcode, nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Barcode Item")
}

func TestEquipmentLookupBarcode_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/lookup/barcode/NONEXISTENT", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ---------------------------------------------------------------------------
// Equipment — LookupRFID
// ---------------------------------------------------------------------------

func TestEquipmentLookupRFID_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	eq := h.seedEquipment(id, "RFID Lookup Item")
	eq.RFIDTag = "RFID-TAG-123"

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/lookup/rfid/RFID-TAG-123", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "RFID Lookup Item")
}

func TestEquipmentLookupRFID_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/lookup/rfid/NONEXISTENT", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ---------------------------------------------------------------------------
// Equipment — Table-driven status tests
// ---------------------------------------------------------------------------

func TestEquipmentUpdateStatus_AllValid(t *testing.T) {
	validStatuses := []string{"available", "reserved", "checked_out", "in_maintenance", "damaged", "retired"}

	for _, status := range validStatuses {
		t.Run(status, func(t *testing.T) {
			h := newTestHarness()
			id := uuid.New()
			h.seedEquipment(id, "Status Test")

			req := testutil.NewJSONRequest("PATCH", fmt.Sprintf("/api/v1/equipment/%s/status", id), map[string]any{
				"status": status,
			})
			req.Header.Set("Authorization", "Bearer "+h.adminToken())
			w := h.do(req)

			testutil.AssertStatus(t, w, 204)
		})
	}
}

func TestEquipmentUpdateCondition_AllValid(t *testing.T) {
	validConditions := []string{"operational", "good", "fair", "damaged", "decommissioned"}

	for _, condition := range validConditions {
		t.Run(condition, func(t *testing.T) {
			h := newTestHarness()
			id := uuid.New()
			h.seedEquipment(id, "Condition Test")

			req := testutil.NewJSONRequest("PATCH", fmt.Sprintf("/api/v1/equipment/%s/condition", id), map[string]any{
				"condition": condition,
			})
			req.Header.Set("Authorization", "Bearer "+h.adminToken())
			w := h.do(req)

			testutil.AssertStatus(t, w, 204)
		})
	}
}
