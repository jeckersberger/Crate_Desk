package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

// ---------------------------------------------------------------------------
// Availability — CheckSingle
// ---------------------------------------------------------------------------

func TestAvailabilityCheckSingle_Success(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()
	h.seedEquipment(eqID, "Avail Item")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/availability-check", map[string]any{
		"equipment_id": eqID.String(),
		"start_date":   "2026-05-01",
		"end_date":     "2026-05-05",
		"quantity":     2,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "feasible")
}

func TestAvailabilityCheckSingle_EquipmentNotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/availability-check", map[string]any{
		"equipment_id": uuid.New().String(),
		"quantity":     1,
		"start_date":   "2026-05-01", "end_date": "2026-05-01",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestAvailabilityCheckSingle_ViewerAllowed(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Viewer item")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/availability-check", map[string]any{
		"equipment_id": id.String(),
		"quantity":     1,
		"start_date":   "2026-05-01", "end_date": "2026-05-01",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAvailabilityCheckSingle_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/availability-check", map[string]any{
		"equipment_id": uuid.New().String(),
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// Availability — CheckBatch
// ---------------------------------------------------------------------------

func TestAvailabilityCheckBatch_Success(t *testing.T) {
	h := newTestHarness()
	eqID1 := uuid.New()
	eqID2 := uuid.New()
	h.seedEquipment(eqID1, "Batch Item 1")
	h.seedEquipment(eqID2, "Batch Item 2")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/batch-availability", map[string]any{
		"items": []map[string]any{
			{"equipment_id": eqID1.String(), "quantity": 1, "start_date": "2026-05-01", "end_date": "2026-05-01"},
			{"equipment_id": eqID2.String(), "quantity": 2, "start_date": "2026-05-01", "end_date": "2026-05-01"},
		},
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAvailabilityCheckBatch_EmptyItems(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/batch-availability", map[string]any{
		"items": []map[string]any{},
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityCheckBatch_ViewerValidatesBody(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment/batch-availability", map[string]any{
		"items": []map[string]any{},
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// Availability — ListAvailability (GET)
// ---------------------------------------------------------------------------

func TestAvailabilityList_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/availability?from=2026-05-01&to=2026-05-10", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestShortagesNeedValidRange(t *testing.T) {
	h := newTestHarness()
	for path, status := range map[string]int{
		"/api/v1/equipment/shortages?from=2026-05-01&to=2026-05-10":     200,
		"/api/v1/equipment/shortages?from=2026-05-10&to=2026-05-01":     400,
		"/api/v1/equipment/shortages":                                   400,
		"/api/v1/equipment/shortages?from=2026-05-01&to=2026-05-10&x=1": 400,
	} {
		req := testutil.NewJSONRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+h.viewerToken())
		testutil.AssertStatus(t, h.do(req), status)
	}
	testutil.AssertStatus(t, h.do(testutil.NewJSONRequest("GET", "/api/v1/equipment/shortages?from=2026-05-01&to=2026-05-10", nil)), 401)
}

func TestAvailabilityList_MissingFrom(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/availability?to=2026-05-10", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityList_MissingTo(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/availability?from=2026-05-01", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityList_ToBeforeFrom(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/availability?from=2026-05-10&to=2026-05-01", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityList_InvalidCategoryID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/availability?from=2026-05-01&to=2026-05-10&category_id=invalid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityList_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/availability?from=2026-05-01&to=2026-05-10", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// Availability — GetItemAvailability
// ---------------------------------------------------------------------------

func TestAvailabilityGetItem_Success(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()
	h.seedEquipment(eqID, "Item Avail")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+eqID.String()+"/availability?from=2026-05-01&to=2026-05-10", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestAvailabilityGetItem_MissingDates(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()
	h.seedEquipment(eqID, "Item Avail")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+eqID.String()+"/availability", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityGetItem_ToBeforeFrom(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()
	h.seedEquipment(eqID, "Item Avail")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+eqID.String()+"/availability?from=2026-05-10&to=2026-05-01", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityGetItem_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/bad-uuid/availability?from=2026-05-01&to=2026-05-10", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAvailabilityGetItem_EquipmentNotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+uuid.New().String()+"/availability?from=2026-05-01&to=2026-05-10", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}
