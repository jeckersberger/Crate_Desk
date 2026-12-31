package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

// ---------------------------------------------------------------------------
// EquipmentType — List
// ---------------------------------------------------------------------------

func TestEquipmentTypeList_Success(t *testing.T) {
	h := newTestHarness()
	h.seedEquipmentType(uuid.New(), "Moving Head")
	h.seedEquipmentType(uuid.New(), "PAR Can")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment-types", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestEquipmentTypeList_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment-types", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// EquipmentType — Get
// ---------------------------------------------------------------------------

func TestEquipmentTypeGet_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "Dimmer Pack")

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment-types/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Dimmer Pack")
}

func TestEquipmentTypeGet_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment-types/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestEquipmentTypeGet_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/equipment-types/bad-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// EquipmentType — Create
// ---------------------------------------------------------------------------

func TestEquipmentTypeCreate_LegacyRouteConflicts(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types", map[string]any{
		"name":                      "Fog Machine",
		"default_rental_price_day":  2000,
		"default_rental_price_week": 10000,
		"default_replacement_value": 50000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeCreate_ManagerAllowed(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types", map[string]any{
		"name":                      "Haze Machine",
		"default_rental_price_day":  1500,
		"default_rental_price_week": 8000,
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeCreate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types", map[string]any{
		"name": "Test",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestEquipmentTypeCreate_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types", map[string]any{
		"default_rental_price_day": 1000,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

// ---------------------------------------------------------------------------
// EquipmentType — Update
// ---------------------------------------------------------------------------

func TestEquipmentTypeUpdate_LegacyRouteConflicts(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "Old Type Name")

	req := testutil.NewJSONRequest("PUT", "/api/v1/equipment-types/"+id.String(), map[string]any{
		"name": "New Type Name",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeUpdate_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/equipment-types/"+uuid.New().String(), map[string]any{
		"name": "Missing",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

// ---------------------------------------------------------------------------
// EquipmentType — Delete
// ---------------------------------------------------------------------------

func TestEquipmentTypeDelete_AdminAllowed(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "DeleteType")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/equipment-types/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeDelete_ManagerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "NoDelete")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/equipment-types/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestEquipmentTypeDelete_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/equipment-types/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

// ---------------------------------------------------------------------------
// EquipmentType — BulkCreate
// ---------------------------------------------------------------------------

func TestEquipmentTypeBulkCreate_LegacyRouteConflicts(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "LED Spot")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types/"+id.String()+"/create-items", map[string]any{
		"count":        3,
		"name_prefix":  "LED Spot",
		"start_number": 1,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeBulkCreate_MissingPrefix(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "LED Spot")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types/"+id.String()+"/create-items", map[string]any{
		"count": 3,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeBulkCreate_ZeroCount(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "LED Spot")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types/"+id.String()+"/create-items", map[string]any{
		"count":       0,
		"name_prefix": "Spot",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeBulkCreate_TypeNotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types/"+uuid.New().String()+"/create-items", map[string]any{
		"count":        2,
		"name_prefix":  "Item",
		"start_number": 1,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestEquipmentTypeBulkCreate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipmentType(id, "LED Spot")

	req := testutil.NewJSONRequest("POST", "/api/v1/equipment-types/"+id.String()+"/create-items", map[string]any{
		"count":       2,
		"name_prefix": "Spot",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}
