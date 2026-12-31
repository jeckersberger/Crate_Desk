package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

// ---------------------------------------------------------------------------
// Category — List
// ---------------------------------------------------------------------------

func TestCategoryList_Success(t *testing.T) {
	h := newTestHarness()
	h.seedCategory(uuid.New(), "Licht")
	h.seedCategory(uuid.New(), "Ton")

	req := testutil.NewJSONRequest("GET", "/api/v1/categories", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestCategoryList_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/categories", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestCategoryList_Empty(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/categories", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// ---------------------------------------------------------------------------
// Category — Get
// ---------------------------------------------------------------------------

func TestCategoryGet_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedCategory(id, "Video")

	req := testutil.NewJSONRequest("GET", "/api/v1/categories/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Video")
}

func TestCategoryGet_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/categories/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestCategoryGet_InvalidUUID(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/categories/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// ---------------------------------------------------------------------------
// Category — Create
// ---------------------------------------------------------------------------

func TestCategoryCreate_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/categories", map[string]any{
		"name": "Rigging",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "Rigging")
}

func TestCategoryCreate_ManagerAllowed(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/categories", map[string]any{
		"name": "Strom",
	})
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

func TestCategoryCreate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/categories", map[string]any{
		"name": "Strom",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestCategoryCreate_MissingName(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/categories", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCategoryCreate_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/categories", map[string]any{
		"name": "Nope",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// ---------------------------------------------------------------------------
// Category — Update
// ---------------------------------------------------------------------------

func TestCategoryUpdate_Success(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedCategory(id, "Old Cat")

	req := testutil.NewJSONRequest("PUT", "/api/v1/categories/"+id.String(), map[string]any{
		"name": "Renamed Cat",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Renamed Cat")
}

func TestCategoryUpdate_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/categories/"+uuid.New().String(), map[string]any{
		"name": "Missing",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestCategoryUpdate_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedCategory(id, "SomeCat")

	req := testutil.NewJSONRequest("PUT", "/api/v1/categories/"+id.String(), map[string]any{
		"name": "Updated",
	})
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

// ---------------------------------------------------------------------------
// Category — Delete
// ---------------------------------------------------------------------------

func TestCategoryDelete_AdminAllowed(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedCategory(id, "DeleteMe")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/categories/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestCategoryDelete_ManagerForbidden(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedCategory(id, "NoDelete")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/categories/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestCategoryDelete_HasChildren(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedCategory(id, "Parent")
	h.categoryRepo.children[id] = true

	req := testutil.NewJSONRequest("DELETE", "/api/v1/categories/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestCategoryDelete_HasEquipment(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedCategory(id, "WithEquip")
	h.categoryRepo.equipment[id] = true

	req := testutil.NewJSONRequest("DELETE", "/api/v1/categories/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}
