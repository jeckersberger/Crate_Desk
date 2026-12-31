package httphandler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// --- GetAll Config ---

func TestConfigGetAll_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	// Pre-populate a config entry.
	h.configRepo.configs["theme"] = json.RawMessage(`{"color":"blue"}`)

	req := testutil.NewJSONRequest("GET", "/api/v1/config/", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "theme")
	testutil.AssertBodyContains(t, w, "blue")
}

func TestModulesForOtherServices(t *testing.T) {
	repo, key, tenant := newMockConfigRepo(), strings.Repeat("s", 32), uuid.New()
	noop := func(next http.Handler) http.Handler { return next }
	health := func(http.ResponseWriter, *http.Request) {}
	router := httphandler.NewRouter(&httphandler.AuthHandler{}, &httphandler.UserHandler{}, &httphandler.TenantHandler{}, &httphandler.SetupHandler{},
		httphandler.NewConfigHandler(application.NewConfigService(repo, zerolog.Nop()), zerolog.Nop()),
		health, health, testutil.TestJWTMiddleware(), noop, noop, noop, noop, httphandler.RouterOptions{ServiceCredential: key})
	ask := func(credential string) *httptest.ResponseRecorder {
		req := testutil.NewJSONRequest("GET", "/internal/v1/companies/"+tenant.String()+"/modules", nil)
		req.Header.Set("X-Service-Credential", credential)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	testutil.AssertStatus(t, ask("falsch"), 401)
	repo.configs["modules.enabled"] = json.RawMessage(`["warehouse"]`)
	testutil.AssertBodyContains(t, ask(key), `"modules":["warehouse"]`)
}

func TestConfigGetAll_Empty(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("GET", "/api/v1/config/", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestConfigGetAll_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/config/", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Get Config ---

func TestConfigGet_Existing(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	h.configRepo.configs["locale"] = json.RawMessage(`"de-DE"`)

	req := testutil.NewJSONRequest("GET", "/api/v1/config/locale", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "locale")
}

func TestConfigGet_NotFound(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("GET", "/api/v1/config/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	// The mock returns domain.ErrUserNotFound for missing keys. The config service
	// wraps it, and HandleError finds the underlying *AppError -> 404.
	testutil.AssertStatus(t, w, 404)
}

func TestConfigGet_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/config/theme", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Set Config ---

func TestConfigSet_AdminSuccess(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("PUT", "/api/v1/config/theme", map[string]any{
		"value": map[string]any{"color": "red", "font": "sans-serif"},
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)

	// Verify the config was stored.
	if _, ok := h.configRepo.configs["theme"]; !ok {
		t.Error("expected config 'theme' to be stored")
	}
}

func TestConfigSet_MissingValue(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("PUT", "/api/v1/config/theme", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestConfigSet_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	token := testutil.MakeTestToken(h.adminID, h.tenantID, "admin@test.de", "user")

	req := testutil.NewJSONRequest("PUT", "/api/v1/config/theme", map[string]any{
		"value": "something",
	})
	req.Header.Set("Authorization", "Bearer "+token)
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestConfigSet_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/config/theme", map[string]any{
		"value": "something",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Delete Config ---

func TestConfigDelete_AdminSuccess(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	h.configRepo.configs["old-key"] = json.RawMessage(`"discard"`)

	req := testutil.NewJSONRequest("DELETE", "/api/v1/config/old-key", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)

	if _, ok := h.configRepo.configs["old-key"]; ok {
		t.Error("expected config 'old-key' to be deleted")
	}
}

func TestConfigDelete_NonAdminForbidden(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	token := testutil.MakeTestToken(h.adminID, h.tenantID, "admin@test.de", "viewer")

	req := testutil.NewJSONRequest("DELETE", "/api/v1/config/secret", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestConfigDelete_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("DELETE", "/api/v1/config/secret", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}
