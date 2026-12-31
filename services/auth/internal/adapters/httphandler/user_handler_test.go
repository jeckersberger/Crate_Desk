package httphandler_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// --- helpers ---

// seedUser adds a user with the given role into the harness mock and returns its ID.
func seedUser(h *testHarness, email, firstName, lastName, role string) uuid.UUID {
	id := uuid.New()
	hash, _ := application.HashPassword("password123")
	h.userRepo.users[id] = &domain.User{
		ID:           id,
		TenantID:     h.tenantID,
		Email:        email,
		PasswordHash: hash,
		FirstName:    firstName,
		LastName:     lastName,
		Role:         role,
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	return id
}

// userToken returns a signed JWT for a non-admin user.
func (h *testHarness) userToken() string {
	return testutil.MakeTestToken(h.adminID, h.tenantID, "user@test.de", domain.RoleUser)
}

// --- List Users ---

func TestListUsers_AdminSuccess(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")
	seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("GET", "/api/v1/users/", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "alice@test.de")
	testutil.AssertBodyContains(t, w, "admin@test.de")
}

func TestListUsers_ManagerAllowed(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	managerID := seedUser(h, "mgr@test.de", "Mgr", "One", domain.RoleManager)
	token := testutil.MakeTestToken(managerID, h.tenantID, "mgr@test.de", domain.RoleManager)

	req := testutil.NewJSONRequest("GET", "/api/v1/users/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestListUsers_ViewerForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")

	viewerID := seedUser(h, "viewer@test.de", "View", "Er", domain.RoleViewer)
	token := testutil.MakeTestToken(viewerID, h.tenantID, "viewer@test.de", domain.RoleViewer)

	req := testutil.NewJSONRequest("GET", "/api/v1/users/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestListNames_OnlyNamesAndNotForViewers(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("musterfirma")
	seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	for role, status := range map[string]int{domain.RoleAdmin: 200, domain.RoleManager: 200, domain.RoleUser: 200, domain.RoleViewer: 403} {
		req := testutil.NewJSONRequest("GET", "/api/v1/users/names", nil)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), h.tenantID, "x@test.de", role))
		w := h.do(req)
		testutil.AssertStatus(t, w, status)
		if status == 200 {
			testutil.AssertBodyContains(t, w, "Alice Wonder")
			testutil.AssertBodyNotContains(t, w, "alice@test.de")
			testutil.AssertBodyNotContains(t, w, "role")
		}
	}
}

func TestListUsers_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/users/", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Create User ---

func TestCreateUser_AdminSuccess(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/users/", map[string]any{
		"email":      "new@test.de",
		"password":   "securepass1",
		"first_name": "New",
		"last_name":  "User",
		"role":       "user",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "new@test.de")
	testutil.AssertBodyContains(t, w, "New")
}

func TestCreateUser_MissingFields(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/users/", map[string]any{
		"email": "partial@test.de",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCreateUser_DuplicateEmail(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/users/", map[string]any{
		"email":      "admin@test.de",
		"password":   "securepass1",
		"first_name": "Dup",
		"last_name":  "User",
		"role":       "user",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 409)
}

func TestCreateUser_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")

	req := testutil.NewJSONRequest("POST", "/api/v1/users/", map[string]any{
		"email":      "new@test.de",
		"password":   "securepass1",
		"first_name": "New",
		"last_name":  "User",
		"role":       "user",
	})
	req.Header.Set("Authorization", "Bearer "+h.userToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestCreateUser_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/users/", map[string]any{
		"email":      "new@test.de",
		"password":   "securepass1",
		"first_name": "New",
		"last_name":  "User",
		"role":       "user",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Get User ---

func TestGetUser_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("GET", fmt.Sprintf("/api/v1/users/%s", uid.String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "alice@test.de")
}

func TestGetUser_NotFound(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("GET", fmt.Sprintf("/api/v1/users/%s", uuid.New().String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestGetUser_InvalidUUID(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("GET", "/api/v1/users/not-a-uuid", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestGetUser_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", fmt.Sprintf("/api/v1/users/%s", uuid.New().String()), nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Update User ---

func TestUpdateUser_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s", uid.String()), map[string]any{
		"first_name": "Alicia",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Alicia")
}

func TestUpdateUser_NotFound(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s", uuid.New().String()), map[string]any{
		"first_name": "Ghost",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestUpdateUser_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s", uid.String()), map[string]any{
		"first_name": "Hacker",
	})
	req.Header.Set("Authorization", "Bearer "+h.userToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestUpdateUser_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s", uuid.New().String()), map[string]any{
		"first_name": "Hacker",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Update Role ---

func TestUpdateRole_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/role", uid.String()), map[string]any{
		"role": "manager",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestUpdateRole_MissingRole(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/role", uid.String()), map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestUpdateRole_InvalidRole(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/role", uid.String()), map[string]any{
		"role": "superadmin",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
	testutil.AssertBodyContains(t, w, "INVALID_ROLE")
}

func TestUpdateRole_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/role", uid.String()), map[string]any{
		"role": "admin",
	})
	req.Header.Set("Authorization", "Bearer "+h.userToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestUpdateRole_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/role", uuid.New().String()), map[string]any{
		"role": "admin",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Delete User ---

func TestDeleteUser_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("DELETE", fmt.Sprintf("/api/v1/users/%s", uid.String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestDeleteUser_NotFound(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("DELETE", fmt.Sprintf("/api/v1/users/%s", uuid.New().String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestDeleteUser_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("DELETE", fmt.Sprintf("/api/v1/users/%s", uid.String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.userToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestDeleteUser_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", fmt.Sprintf("/api/v1/users/%s", uuid.New().String()), nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

func TestDeleteUser_RejectsOwnAccount(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("DELETE", fmt.Sprintf("/api/v1/users/%s", h.adminID.String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
	testutil.AssertBodyContains(t, w, "SELF_DEACTIVATION")
}

// --- Activate User ---

func TestActivateUser_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)
	h.userRepo.users[uid].IsActive = false

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/activate", uid.String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
	if !h.userRepo.users[uid].IsActive {
		t.Fatal("expected user to be active")
	}
}

func TestActivateUser_NotFound(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/activate", uuid.New().String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(req), 404)
}

func TestActivateUser_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	uid := seedUser(h, "alice@test.de", "Alice", "Wonder", domain.RoleUser)

	req := testutil.NewJSONRequest("PUT", fmt.Sprintf("/api/v1/users/%s/activate", uid.String()), nil)
	req.Header.Set("Authorization", "Bearer "+h.userToken())
	testutil.AssertStatus(t, h.do(req), 403)
}

// --- Invite ---

func TestInvite_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/users/invite", map[string]any{
		"email":      "invite@test.de",
		"first_name": "Invite",
		"last_name":  "User",
		"role":       "user",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "temp_password")
	testutil.AssertBodyContains(t, w, "invite@test.de")
}

func TestInvite_MissingEmail(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/users/invite", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestInvite_MissingName(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/users/invite", map[string]any{
		"email": "invite@test.de",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(req), 400)
}

func TestInvite_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	userID := uuid.New()
	token := testutil.MakeTestToken(userID, h.tenantID, "user@test.de", "user")
	req := testutil.NewJSONRequest("POST", "/api/v1/users/invite", map[string]any{
		"email": "invite@test.de",
	})
	req.Header.Set("Authorization", "Bearer "+token)
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}
