package httphandler_test

import (
	"testing"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

// --- GetCurrent Tenant ---

func TestGetCurrentTenant_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("GET", "/api/v1/tenants/current", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Test Tenant")
	testutil.AssertBodyContains(t, w, "muster-verleih")
}

func TestGetCurrentTenant_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/tenants/current", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Update Tenant ---

func TestUpdateTenant_AdminSuccess(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("PUT", "/api/v1/tenants/current", map[string]any{
		"name":  "Updated Company",
		"email": "info@updated.de",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Updated Company")
}

func TestUpdateTenant_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	// Create a user-role token using the admin ID but with "user" role.
	token := testutil.MakeTestToken(h.adminID, h.tenantID, "admin@test.de", "user")

	req := testutil.NewJSONRequest("PUT", "/api/v1/tenants/current", map[string]any{
		"name": "Hacker Inc.",
	})
	req.Header.Set("Authorization", "Bearer "+token)
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestUpdateTenant_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/tenants/current", map[string]any{
		"name": "No Auth",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestUpdateTenant_InvalidBody(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	// Send invalid JSON body.
	req := testutil.NewJSONRequest("PUT", "/api/v1/tenants/current", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	req.Header.Set("Content-Type", "application/json")
	// Sending a nil body with Content-Type set - the handler should handle empty body.
	// json.Decoder on an empty body returns EOF, which is caught by the Decode error path.
	w := h.do(req)

	// With nil body, NewJSONRequest sets reader to nil. The decode will fail.
	testutil.AssertStatus(t, w, 400)
}
