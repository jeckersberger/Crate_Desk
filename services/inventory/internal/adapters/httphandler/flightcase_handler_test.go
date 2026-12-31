package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ---------------------------------------------------------------------------
// Flightcase — List
// ---------------------------------------------------------------------------

func TestFlightcaseList_Success(t *testing.T) {
	h := newTestHarness()
	h.seedFlightcase(uuid.New(), "FC Audio")
	h.seedFlightcase(uuid.New(), "FC Video")

	req := testutil.NewJSONRequest("GET", "/api/v1/flightcases", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestFlightcaseList_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/flightcases", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// Flightcase — Get
// ---------------------------------------------------------------------------

func TestFlightcaseGet_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedFlightcase(id, "FC Licht")

	req := testutil.NewJSONRequest("GET", "/api/v1/flightcases/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "FC Licht")
}

func TestFlightcaseGet_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/flightcases/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestFlightcaseGet_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/flightcases/bad-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// Flightcase — Create
// ---------------------------------------------------------------------------

func TestFlightcaseCreate_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases", map[string]any{
		"name":    "New Flightcase",
		"barcode": "FC-NEW-001",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "New Flightcase")
}

func TestFlightcaseCreate_ManagerAllowed(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases", map[string]any{
		"name": "Manager FC",
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

func TestFlightcaseCreate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases", map[string]any{
		"name": "Viewer FC",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestFlightcaseCreate_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// Flightcase — Update
// ---------------------------------------------------------------------------

func TestFlightcaseUpdate_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedFlightcase(id, "Old FC")

	req := testutil.NewJSONRequest("PUT", "/api/v1/flightcases/"+id.String(), map[string]any{
		"name": "Renamed FC",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Renamed FC")
}

func TestFlightcaseUpdate_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/flightcases/"+uuid.New().String(), map[string]any{
		"name": "Missing",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ---------------------------------------------------------------------------
// Flightcase — Delete
// ---------------------------------------------------------------------------

func TestFlightcaseDelete_AdminAllowed(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedFlightcase(id, "DeleteFC")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/flightcases/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestFlightcaseDelete_ManagerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedFlightcase(id, "NoDeleteFC")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/flightcases/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestFlightcaseDelete_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/flightcases/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ---------------------------------------------------------------------------
// Flightcase — AddItem
// ---------------------------------------------------------------------------

func TestFlightcaseAddItem_Success(t *testing.T) {
	h := newTestHarness()
	fcID := uuid.New()
	h.seedFlightcase(fcID, "Case A")
	eqID := uuid.New()
	h.seedEquipment(eqID, "Item In Case")

	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases/"+fcID.String()+"/items", map[string]any{
		"equipment_id": eqID.String(),
		"quantity":     1,
		"sort_order":   0,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

func TestFlightcaseAddItem_FlightcaseNotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases/"+uuid.New().String()+"/items", map[string]any{
		"equipment_id": uuid.New().String(),
		"quantity":     1,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestFlightcaseAddItem_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	fcID := uuid.New()
	h.seedFlightcase(fcID, "Case B")

	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases/"+fcID.String()+"/items", map[string]any{
		"equipment_id": uuid.New().String(),
		"quantity":     1,
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

// ---------------------------------------------------------------------------
// Flightcase — RemoveItem
// ---------------------------------------------------------------------------

func TestFlightcaseRemoveItem_Success(t *testing.T) {
	h := newTestHarness()
	fcID := uuid.New()
	h.seedFlightcase(fcID, "Case C")
	itemID := uuid.New()
	h.flightcaseRepo.items[itemID] = &domain.FlightcaseItem{
		ID:           itemID,
		FlightcaseID: fcID,
		EquipmentID:  uuid.New(),
		Quantity:     1,
	}

	req := testutil.NewJSONRequest("DELETE", "/api/v1/flightcases/"+fcID.String()+"/items/"+itemID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestFlightcaseRemoveItem_ManagerForbidden(t *testing.T) {
	h := newTestHarness()
	fcID := uuid.New()
	h.seedFlightcase(fcID, "Case D")
	itemID := uuid.New()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/flightcases/"+fcID.String()+"/items/"+itemID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

// ---------------------------------------------------------------------------
// Flightcase — GetItems
// ---------------------------------------------------------------------------

func TestFlightcaseGetItems_Success(t *testing.T) {
	h := newTestHarness()
	fcID := uuid.New()
	h.seedFlightcase(fcID, "Case E")

	req := testutil.NewJSONRequest("GET", "/api/v1/flightcases/"+fcID.String()+"/items", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestFlightcaseGetItems_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/flightcases/bad-uuid/items", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}
func TestLegacyFlightcaseDeleteMustMatchRoute(t *testing.T) {
	h := newTestHarness()
	a, b, itemID := uuid.New(), uuid.New(), uuid.New()
	h.seedFlightcase(a, "A")
	h.seedFlightcase(b, "B")
	h.flightcaseRepo.items[itemID] = &domain.FlightcaseItem{ID: itemID, FlightcaseID: a, EquipmentID: uuid.New(), Quantity: 1}
	req := testutil.NewJSONRequest("DELETE", "/api/v1/flightcases/"+b.String()+"/items/"+itemID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	if w.Code < 400 || h.flightcaseRepo.items[itemID] == nil {
		t.Fatal("wrong case removed membership")
	}
}
