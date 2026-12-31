package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func (h *testHarness) loginFrom(address, password string) int {
	req := testutil.NewJSONRequest("POST", "/api/v1/auth/login", map[string]any{"email": "admin@test.de", "password": password, "tenant_slug": "firma"})
	req.RemoteAddr = "172.18.0.2:4000"
	req.Header.Set("X-Forwarded-For", address)
	return h.do(req).Code
}

func TestLogin_StrangersCannotLockTheUserOut(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	const office, stranger, tunnel = "203.0.113.7", "198.51.100.9", "172.18.0.1"
	if code := h.loginFrom(office, "test1234"); code != 200 {
		t.Fatalf("first sign-in: %d", code)
	}
	if code := h.loginFrom(tunnel, "test1234"); code != 200 {
		t.Fatalf("sign-in through the tunnel: %d", code)
	}
	for range 5 {
		if code := h.loginFrom(stranger, "wrong-guess"); code != 401 {
			t.Fatalf("guess: %d", code)
		}
	}
	if code := h.loginFrom(stranger, "test1234"); code != 403 {
		t.Fatalf("an unknown address must wait: %d", code)
	}
	if code := h.loginFrom(tunnel, "test1234"); code != 403 {
		t.Fatalf("an internal address must not vouch for a user: %d", code)
	}
	if code := h.loginFrom(office, "test1234"); code != 200 {
		t.Fatalf("the known address must still get in: %d", code)
	}
}

func TestLogin_DisabledAccountIsOnlyRevealedWithThePassword(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	h.userRepo.users[h.adminID].IsActive = false
	if code := h.loginFrom("203.0.113.7", "wrong-guess"); code != 401 {
		t.Fatalf("wrong password: %d", code)
	}
	if code := h.loginFrom("203.0.113.7", "test1234"); code != 403 {
		t.Fatalf("right password: %d", code)
	}
}

func TestProfile_NewAddressNeedsThePassword(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	mail := &recordedMail{}
	h.users.SetMailer(mail)
	put := func(body map[string]any) int {
		return h.request("PUT", "/api/v1/auth/profile", h.adminToken(), body).Code
	}
	if code := put(map[string]any{"email": "admin@test.de", "first_name": "Neu"}); code != 200 {
		t.Fatalf("unchanged address needs no password: %d", code)
	}
	for _, password := range []string{"", "wrong-guess"} {
		if code := put(map[string]any{"email": "new@test.de", "current_password": password}); code != 400 {
			t.Fatalf("password %q: %d", password, code)
		}
	}
	if h.userRepo.users[h.adminID].Email != "admin@test.de" || len(mail.sent) != 0 {
		t.Fatal("a refused change must have no effect")
	}
	if code := put(map[string]any{"email": "new@test.de", "current_password": "test1234"}); code != 200 {
		t.Fatalf("right password: %d", code)
	}
	if len(mail.sent) != 1 || mail.sent[0] != "admin@test.de>new@test.de" {
		t.Fatalf("the previous address must be informed: %v", mail.sent)
	}
}

type recordedMail struct{ sent []string }

func (m *recordedMail) EmailChanged(_ uuid.UUID, previous, current string) {
	m.sent = append(m.sent, previous+">"+current)
}

func TestInvite_StartPasswordMustBeReplaced(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", "test1234")
	w := h.request("POST", "/api/v1/users/invite", h.adminToken(), map[string]any{"email": "neu@test.de", "first_name": "Neue", "last_name": "Person"})
	testutil.AssertStatus(t, w, 201)
	start := testutil.ParseEnvelope(t, w)["temp_password"].(string)
	signIn := func(password string) (string, bool) {
		w := h.request("POST", "/api/v1/auth/login", "", map[string]any{"email": "neu@test.de", "password": password, "tenant_slug": "firma"})
		testutil.AssertStatus(t, w, 200)
		data := testutil.ParseEnvelope(t, w)
		return data["tokens"].(map[string]any)["access_token"].(string), data["user"].(map[string]any)["must_change_password"].(bool)
	}
	token, must := signIn(start)
	if !must {
		t.Fatal("the start password must be replaced")
	}
	testutil.AssertStatus(t, h.request("PUT", "/api/v1/auth/password", token, map[string]any{"old_password": start, "new_password": "eigenes-passwort"}), 204)
	if _, must = signIn("eigenes-passwort"); must {
		t.Fatal("an own password is final")
	}
}

func TestConfig_MailServerOnlyForAdmins(t *testing.T) {
	h := newTestHarness()
	h.configRepo.configs["email.smtp"] = []byte(`{"host":"mail.example.invalid"}`)
	testutil.AssertStatus(t, h.request("GET", "/api/v1/config/email.smtp", h.userToken(), nil), 403)
	testutil.AssertStatus(t, h.request("GET", "/api/v1/config/email.smtp", h.adminToken(), nil), 200)
}
