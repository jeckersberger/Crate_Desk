package httphandler_test

import (
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

func qrToken(t *testing.T, h *testHarness, access string) string {
	t.Helper()
	w := h.post("/api/v1/auth/qr-generate", access, nil)
	testutil.AssertStatus(t, w, 200)
	return testutil.ParseEnvelope(t, w)["token"].(string)
}

func (h *testHarness) qrLogin(token string) int {
	return h.post("/api/v1/auth/qr-login", "", map[string]any{"qr_token": token}).Code
}

func TestTwoFactorBypass_QRLogin(t *testing.T) {
	h, p := twoFactorHarness(t)
	early, _ := tokens(t, h.signIn("admin@test.de"))
	before := qrToken(t, h, early)
	access, refresh, _ := p.enrol("admin@test.de")
	if code := h.qrLogin(before); code != 401 {
		t.Fatalf("a QR code created before the second step must be void: %d", code)
	}
	// Aus dem Browser, der den zweiten Schritt erfüllt hat, bleibt die Anmeldung am Scanner möglich.
	_, scanner := tokens(t, h.post("/api/v1/auth/qr-login", "", map[string]any{"qr_token": qrToken(t, h, access)}))
	for _, token := range []string{refresh, scanner} {
		testutil.AssertStatus(t, h.post("/api/v1/auth/refresh", "", map[string]any{"refresh_token": token}), 200)
	}

	// Auch wenn ein alter Code die Bereinigung übersteht, prüft das Einlösen selbst.
	leftover := &domain.QRLoginToken{TenantID: h.tenantID, UserID: h.adminID, Token: "leftover", ExpiresAt: time.Now().Add(time.Minute)}
	h.qrRepo.tokens[h.adminID] = leftover
	if code := h.qrLogin("leftover"); code != 401 {
		t.Fatalf("leftover QR code: %d", code)
	}
}

func TestTwoFactorBypass_AdministratorCannotCreateQRCodesForOthers(t *testing.T) {
	h, p := twoFactorHarness(t)
	h.addUser(t, "erika@test.de", domain.RoleUser)
	p.enrol("erika@test.de")
	admin, _ := tokens(t, h.signIn("admin@test.de"))
	for id, u := range h.userRepo.users {
		if u.Email == "erika@test.de" {
			testutil.AssertStatus(t, h.post("/api/v1/auth/qr-generate", admin, map[string]any{"user_id": id.String()}), 403)
		}
	}
}

func TestTwoFactorBypass_RefreshOfASessionWithoutTheSecondStep(t *testing.T) {
	h, p := twoFactorHarness(t)
	_, refresh := tokens(t, h.signIn("admin@test.de"))
	p.enrol("admin@test.de")
	for _, session := range h.sessionRepo.sessions {
		session.IsActive = true // als wäre die Sitzung im selben Augenblick entstanden
	}
	testutil.AssertStatus(t, h.post("/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh}), 401)
}

func TestTwoFactorBypass_NewPasswordKeepsTheSecondStep(t *testing.T) {
	h, p := twoFactorHarness(t)
	access, _, _ := p.enrol("admin@test.de")
	body := map[string]any{"old_password": testPassword, "new_password": testPassword + "!"}
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/auth/password", access, body), 204)
	w := h.post("/api/v1/auth/login", "", map[string]any{"email": "admin@test.de", "password": testPassword + "!", "tenant_slug": "firma", "two_factor": true})
	challenge(t, w)
}

func TestTwoFactor_MandatoryForManagersAtNextLogin(t *testing.T) {
	h, p := twoFactorHarness(t)
	h.addUser(t, "chef@test.de", domain.RoleManager)
	h.addUser(t, "lager@test.de", domain.RoleUser)
	manager, managerRefresh := tokens(t, h.signIn("chef@test.de"))
	admin, _ := tokens(t, h.signIn("admin@test.de"))

	policy := map[string]any{"mandatory": true}
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/auth/two-factor/policy", manager, policy), 403)
	testutil.AssertStatus(t, h.request("GET", "/api/v1/auth/two-factor/policy", manager, nil), 403)
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/auth/two-factor/policy", admin, policy), 204)
	tokens(t, h.signIn("lager@test.de"))

	// Laufende Sitzungen bleiben, öffnen aber keine neuen Geräte.
	testutil.AssertStatus(t, h.post("/api/v1/auth/refresh", "", map[string]any{"refresh_token": managerRefresh}), 200)
	testutil.AssertStatus(t, h.post("/api/v1/auth/qr-generate", manager, nil), 403)

	w := h.post("/api/v1/auth/login", "", map[string]any{"email": "chef@test.de", "password": testPassword, "tenant_slug": "firma"})
	testutil.AssertStatus(t, w, 403)
	testutil.AssertBodyContains(t, w, "im Browser")

	token, setup := challenge(t, h.signIn("chef@test.de"))
	if !setup {
		t.Fatal("the setup must be required")
	}
	testutil.AssertStatus(t, h.secondStep(token, "123456"), 401)
	w = h.post("/api/v1/auth/login/two-factor/setup", "", map[string]any{"challenge": token})
	testutil.AssertStatus(t, w, 200)
	p.secret = testutil.ParseEnvelope(t, w)["secret"].(string)
	enable := func(code string) map[string]any { return map[string]any{"challenge": token, "code": code} }
	testutil.AssertStatus(t, h.post("/api/v1/auth/login/two-factor/enable", "", enable(p.codeAt(p.now.Add(time.Hour)))), 400)
	w = h.post("/api/v1/auth/login/two-factor/enable", "", enable(p.next()))
	recoveryCodes(t, w)
	access, _ := tokens(t, w)
	testutil.AssertStatus(t, h.post("/api/v1/auth/login/two-factor/enable", "", enable(p.next())), 401)

	// Vorgeschrieben heißt: nicht wieder ausschaltbar.
	off := map[string]any{"password": testPassword, "code": p.next()}
	testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/disable", access, off), 409)
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/auth/two-factor/policy", admin, map[string]any{"mandatory": false}), 204)
	testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/disable", access, off), 204)
}

func TestTwoFactor_DisableNeedsPasswordAndCode(t *testing.T) {
	h, p := twoFactorHarness(t)
	access, _, _ := p.enrol("admin@test.de")
	for _, body := range []map[string]any{
		{"password": testPassword}, {"code": p.next()},
		{"password": "falsch-falsch", "code": p.next()},
		{"password": testPassword, "code": p.codeAt(p.now.Add(time.Hour))},
	} {
		testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/disable", access, body), 400)
	}
	testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/disable", access, map[string]any{"password": testPassword, "code": p.next()}), 204)
	tokens(t, h.signIn("admin@test.de"))
}

func TestTwoFactor_AdministratorResetsAnotherPerson(t *testing.T) {
	h, p := twoFactorHarness(t)
	erika := h.addUser(t, "erika@test.de", domain.RoleUser)
	erikaAccess, erikaRefresh, _ := p.enrol("erika@test.de")
	admin, _ := tokens(t, h.signIn("admin@test.de"))
	path := "/api/v1/users/" + erika.String() + "/two-factor/reset"
	good := map[string]any{"password": testPassword}

	testutil.AssertStatus(t, h.post(path, erikaAccess, good), 403)
	testutil.AssertStatus(t, h.request("GET", "/api/v1/users/two-factor", erikaAccess, nil), 403)
	testutil.AssertStatus(t, h.post(path, admin, map[string]any{"password": "falsch-falsch"}), 400)
	testutil.AssertStatus(t, h.post("/api/v1/users/"+h.adminID.String()+"/two-factor/reset", admin, good), 400)
	if ids := testutil.ParseEnvelopeArray(t, h.request("GET", "/api/v1/users/two-factor", admin, nil)); len(ids) != 1 || ids[0] != erika.String() {
		t.Fatalf("unexpected list %v", ids)
	}

	// Eine fremde Firma erreicht die Person nicht.
	h.userRepo.users[erika].TenantID = h.adminID
	testutil.AssertStatus(t, h.post(path, admin, good), 404)
	h.userRepo.users[erika].TenantID = h.tenantID

	testutil.AssertStatus(t, h.post(path, admin, good), 204)
	testutil.AssertStatus(t, h.post(path, admin, good), 409)
	testutil.AssertStatus(t, h.post("/api/v1/auth/refresh", "", map[string]any{"refresh_token": erikaRefresh}), 401)
	tokens(t, h.signIn("erika@test.de"))
}
