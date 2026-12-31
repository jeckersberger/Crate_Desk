package httphandler_test

import (
	"net/http/httptest"
	"testing"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type loginResult struct{ access, refresh string }

func (h *testHarness) request(method, path, token string, body any) *httptest.ResponseRecorder {
	req := testutil.NewJSONRequest(method, path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return h.do(req)
}

func (h *testHarness) login(t *testing.T, password string) loginResult {
	t.Helper()
	w := h.request("POST", "/api/v1/auth/login", "", map[string]any{"email": "admin@test.de", "password": password, "tenant_slug": "firma"})
	testutil.AssertStatus(t, w, 200)
	tokens := testutil.ParseEnvelope(t, w)["tokens"].(map[string]any)
	return loginResult{tokens["access_token"].(string), tokens["refresh_token"].(string)}
}

func (h *testHarness) refreshStatus(token string) int {
	return h.request("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": token}).Code
}

func TestSessions_RevokeOthersKeepsTheCurrentOne(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	here, laptop, phone := h.login(t, "test1234"), h.login(t, "test1234"), h.login(t, "test1234")

	w := h.request("GET", "/api/v1/auth/sessions", here.access, nil)
	testutil.AssertStatus(t, w, 200)
	sessions := testutil.ParseEnvelopeArray(t, w)
	current := 0
	for _, raw := range sessions {
		session := raw.(map[string]any)
		if session["current"] == true {
			current++
		}
		if _, leaked := session["token_hash"]; leaked {
			t.Fatal("token hash must not be exposed")
		}
	}
	if len(sessions) != 3 || current != 1 {
		t.Fatalf("expected 3 sessions with one current, got %d/%d", len(sessions), current)
	}

	w = h.request("POST", "/api/v1/auth/sessions/revoke-others", here.access, nil)
	testutil.AssertStatus(t, w, 200)
	if got := testutil.ParseEnvelope(t, w)["revoked"]; got != float64(2) {
		t.Fatalf("expected 2 revoked sessions, got %v", got)
	}
	if h.refreshStatus(laptop.refresh) != 401 || h.refreshStatus(phone.refresh) != 401 {
		t.Fatal("revoked sessions must not be refreshed")
	}
	if h.refreshStatus(here.refresh) != 200 {
		t.Fatal("the current session must stay usable")
	}
}

func TestSessions_RevokeOthersNeedsAKnownSession(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	other := h.login(t, "test1234")
	// adminToken carries no session, like tokens issued before this feature.
	testutil.AssertStatus(t, h.request("POST", "/api/v1/auth/sessions/revoke-others", h.adminToken(), nil), 409)
	if h.refreshStatus(other.refresh) != 200 {
		t.Fatal("nothing may be revoked when the current session is unknown")
	}
	testutil.AssertStatus(t, h.request("POST", "/api/v1/auth/sessions/revoke-others", "", nil), 401)
}

func TestRefresh_TokenWorksOnceAndNotForLockedUsers(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	first := h.login(t, "test1234")
	if h.refreshStatus(first.refresh) != 200 || h.refreshStatus(first.refresh) != 401 {
		t.Fatal("a refresh token must be usable exactly once")
	}
	second := h.login(t, "test1234")
	h.userRepo.users[h.adminID].IsActive = false
	if h.refreshStatus(second.refresh) != 401 {
		t.Fatal("a locked user must not refresh")
	}
}

func TestChangePassword_KeepsCurrentSessionOnly(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	here, other := h.login(t, "test1234"), h.login(t, "test1234")

	w := h.request("PUT", "/api/v1/auth/password", here.access, map[string]any{"old_password": "falsch123", "new_password": "neues1234"})
	testutil.AssertStatus(t, w, 400)
	testutil.AssertBodyContains(t, w, "OLD_PASSWORD_WRONG")
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/auth/password", here.access, map[string]any{"old_password": "test1234", "new_password": "neues1234"}), 204)
	if h.refreshStatus(other.refresh) != 401 || h.refreshStatus(here.refresh) != 200 {
		t.Fatal("only other sessions may end")
	}
	h.login(t, "neues1234")
}

func TestConfig_WithdrawnSecretsAreNotReadableOrWritable(t *testing.T) {
	h := newTestHarness()
	h.configRepo.configs["ai.providers"] = []byte(`{"openai":{"key":"fixture-secret"}}`)
	h.configRepo.configs["company.details"] = []byte(`{"name":"Firma"}`)
	w := h.request("GET", "/api/v1/config", h.adminToken(), nil)
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyNotContains(t, w, "fixture-secret")
	testutil.AssertBodyContains(t, w, "company.details")
	testutil.AssertStatus(t, h.request("GET", "/api/v1/config/ai.providers", h.adminToken(), nil), 410)
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/config/integrations", h.adminToken(), map[string]any{"value": map[string]any{}}), 410)
	testutil.AssertStatus(t, h.request("DELETE", "/api/v1/config/ai.providers", h.adminToken(), nil), 204)
}

func TestConfig_SecretsAreRecognisedByContentUnderAnyKey(t *testing.T) {
	h := newTestHarness()
	h.configRepo.configs["ai.provider"] = []byte(`{"provider":"x","api_key":"fixture-secret"}`)
	h.configRepo.configs["old.mailer"] = []byte(`{"accounts":[{"host":"h","smtp-Password":"fixture-secret"}]}`)
	h.configRepo.configs["theme"] = []byte(`{"password_hint_shown":true,"color":"blue"}`)
	w := h.request("GET", "/api/v1/config", h.adminToken(), nil)
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyNotContains(t, w, "fixture-secret")
	testutil.AssertBodyContains(t, w, "theme")
	testutil.AssertBodyContains(t, w, "email.smtp")
	for _, key := range []string{"ai.provider", "old.mailer"} {
		testutil.AssertStatus(t, h.request("GET", "/api/v1/config/"+key, h.adminToken(), nil), 410)
	}
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/config/anything", h.adminToken(), map[string]any{"value": map[string]any{"clientSecret": "x"}}), 410)
	testutil.AssertStatus(t, h.request("DELETE", "/api/v1/config/old.mailer", h.adminToken(), nil), 204)
}

func TestGetUser_OthersOnlyForManagement(t *testing.T) {
	h := newTestHarness()
	h.seedAdmin("admin@test.de", "test1234")
	viewer := testutil.MakeTestToken(h.tenantID, h.tenantID, "viewer@test.de", domain.RoleViewer)
	testutil.AssertStatus(t, h.request("GET", "/api/v1/users/"+h.adminID.String(), viewer, nil), 403)
	manager := testutil.MakeTestToken(h.tenantID, h.tenantID, "manager@test.de", domain.RoleManager)
	testutil.AssertStatus(t, h.request("GET", "/api/v1/users/"+h.adminID.String(), manager, nil), 200)
}

func TestTenantUpdate_RejectsWhatTheColumnsCannotHold(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	for _, body := range []map[string]any{
		{"address_country": "Deutschland"}, {"name": " "}, {"currency": "Euro"}, {"timezone": "Mond/Krater"},
		{"email": "keine-adresse"}, {"logo_url": "javascript:alert(1)"}, {"address_zip": "123456789012345678901"},
	} {
		w := h.request("PUT", "/api/v1/tenants/current", h.adminToken(), body)
		if w.Code != 400 {
			t.Errorf("%v: expected 400, got %d", body, w.Code)
		}
	}
	w := h.request("PUT", "/api/v1/tenants/current", h.adminToken(), map[string]any{"address_country": "at", "iban": "de02 1203 0000 0000 2020 51"})
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, `"DE02120300000000202051"`)
}
