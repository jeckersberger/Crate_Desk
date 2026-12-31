package httphandler_test

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

const testPassword = "test1234"

// phone ist eine nachgebaute Authenticator-App mit eigener Uhr.
type phone struct {
	t      *testing.T
	h      *testHarness
	secret string
	now    time.Time
}

func (p *phone) codeAt(now time.Time) string {
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(p.secret)
	if err != nil {
		p.t.Fatal(err)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(now.Unix()/30))
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[19] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[offset:])&0x7fffffff%1_000_000)
}

// next stellt die Uhr einen Schritt weiter und liefert den neuen Code.
func (p *phone) next() string {
	p.now = p.now.Add(30 * time.Second)
	return p.codeAt(p.now)
}

func newPhone(t *testing.T, h *testHarness) *phone {
	p := &phone{t: t, h: h, now: time.Now()}
	h.twoFactor.service.SetClock(func() time.Time { return p.now })
	return p
}

func twoFactorHarness(t *testing.T) (*testHarness, *phone) {
	t.Helper()
	h := newTestHarness()
	h.seedTenant("firma")
	h.seedAdmin("admin@test.de", testPassword)
	return h, newPhone(t, h)
}

func (h *testHarness) post(path, token string, body map[string]any) *httptest.ResponseRecorder {
	return h.request("POST", path, token, body)
}

func (h *testHarness) signIn(email string) *httptest.ResponseRecorder {
	return h.post("/api/v1/auth/login", "", map[string]any{"email": email, "password": testPassword, "tenant_slug": "firma", "two_factor": true})
}

func tokens(t *testing.T, w *httptest.ResponseRecorder) (access, refresh string) {
	t.Helper()
	testutil.AssertStatus(t, w, 200)
	pair, ok := testutil.ParseEnvelope(t, w)["tokens"].(map[string]any)
	if !ok {
		t.Fatalf("no tokens: %s", w.Body.String())
	}
	return pair["access_token"].(string), pair["refresh_token"].(string)
}

func challenge(t *testing.T, w *httptest.ResponseRecorder) (token string, setup bool) {
	t.Helper()
	testutil.AssertStatus(t, w, 200)
	data := testutil.ParseEnvelope(t, w)
	if data["tokens"] != nil || data["user"] != nil {
		t.Fatal("the password alone must not open the account")
	}
	step := data["two_factor"].(map[string]any)
	return step["challenge"].(string), step["setup_required"].(bool)
}

func recoveryCodes(t *testing.T, w *httptest.ResponseRecorder) []string {
	t.Helper()
	testutil.AssertStatus(t, w, 200)
	var codes []string
	for _, code := range testutil.ParseEnvelope(t, w)["recovery_codes"].([]any) {
		codes = append(codes, code.(string))
	}
	if len(codes) != 10 {
		t.Fatalf("%d recovery codes", len(codes))
	}
	return codes
}

// enrol richtet den zweiten Schritt im Profil ein und liefert Zugang und Codes.
func (p *phone) enrol(email string) (access, refresh string, codes []string) {
	p.t.Helper()
	access, refresh = tokens(p.t, p.h.signIn(email))
	w := p.h.post("/api/v1/auth/two-factor/setup", access, map[string]any{"password": testPassword})
	testutil.AssertStatus(p.t, w, 200)
	p.secret = testutil.ParseEnvelope(p.t, w)["secret"].(string)
	codes = recoveryCodes(p.t, p.h.post("/api/v1/auth/two-factor/enable", access, map[string]any{"code": p.next()}))
	return access, refresh, codes
}

func (h *testHarness) secondStep(challenge, code string) *httptest.ResponseRecorder {
	return h.post("/api/v1/auth/login/two-factor", "", map[string]any{"challenge": challenge, "code": code})
}

func (h *testHarness) addUser(t *testing.T, email, role string) uuid.UUID {
	t.Helper()
	hash, err := application.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	h.userRepo.users[id] = &domain.User{ID: id, TenantID: h.tenantID, Email: email, PasswordHash: hash, FirstName: "Test", LastName: "Person", Role: role, IsActive: true}
	return id
}

func TestTwoFactor_SetupNeedsPasswordAndValidCode(t *testing.T) {
	h, p := twoFactorHarness(t)
	access, _ := tokens(t, h.signIn("admin@test.de"))
	other, otherRefresh := tokens(t, h.signIn("admin@test.de"))
	testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/setup", access, map[string]any{"password": "falsch-falsch"}), 400)
	testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/enable", access, map[string]any{"code": "123456"}), 409)

	w := h.post("/api/v1/auth/two-factor/setup", access, map[string]any{"password": testPassword})
	p.secret = testutil.ParseEnvelope(t, w)["secret"].(string)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the secret must not be cached")
	}
	if strings.Contains(string(h.twoFactor.rows[h.adminID].secret), p.secret) {
		t.Fatal("the secret must be stored encrypted")
	}
	wrong := p.codeAt(p.now.Add(time.Hour))
	testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/enable", access, map[string]any{"code": wrong}), 400)
	tokens(t, h.signIn("admin@test.de")) // noch nicht aktiv

	recoveryCodes(t, h.post("/api/v1/auth/two-factor/enable", access, map[string]any{"code": p.codeAt(p.now)}))
	view := testutil.ParseEnvelope(t, h.request("GET", "/api/v1/auth/two-factor", access, nil))
	if view["enabled"] != true || view["recovery_codes_left"] != float64(10) {
		t.Fatalf("unexpected state %v", view)
	}
	testutil.AssertStatus(t, h.post("/api/v1/auth/refresh", "", map[string]any{"refresh_token": otherRefresh}), 401)
	// Das Zugangstoken der beendeten Sitzung lebt noch kurz, darf aber nichts mehr öffnen.
	testutil.AssertStatus(t, h.post("/api/v1/auth/qr-generate", other, nil), 409)
	testutil.AssertStatus(t, h.post("/api/v1/auth/two-factor/setup", access, map[string]any{"password": testPassword}), 409)
}

func TestTwoFactor_CodeWorksOnceAndIsShownOnlyAfterThePassword(t *testing.T) {
	h, p := twoFactorHarness(t)
	p.enrol("admin@test.de")
	w := h.post("/api/v1/auth/login", "", map[string]any{"email": "admin@test.de", "password": "falsch-falsch", "tenant_slug": "firma", "two_factor": true})
	unknown := h.post("/api/v1/auth/login", "", map[string]any{"email": "niemand@test.de", "password": "falsch-falsch", "tenant_slug": "firma", "two_factor": true})
	if w.Code != 401 || w.Body.String() != unknown.Body.String() {
		t.Fatal("a wrong password must not reveal the second step")
	}

	first, _ := challenge(t, h.signIn("admin@test.de"))
	second, _ := challenge(t, h.signIn("admin@test.de"))
	testutil.AssertStatus(t, h.secondStep(first, p.codeAt(p.now)), 400) // beim Einrichten verbraucht
	code := p.next()
	tokens(t, h.secondStep(first, code))
	testutil.AssertStatus(t, h.secondStep(second, code), 400) // derselbe Code noch einmal
	testutil.AssertStatus(t, h.secondStep(first, p.next()), 401)
	tokens(t, h.secondStep(second, p.codeAt(p.now)))
}

func TestTwoFactor_RecoveryCodeWorksOnce(t *testing.T) {
	h, p := twoFactorHarness(t)
	access, _, codes := p.enrol("admin@test.de")
	first, _ := challenge(t, h.signIn("admin@test.de"))
	tokens(t, h.secondStep(first, strings.ToLower(codes[3])))
	second, _ := challenge(t, h.signIn("admin@test.de"))
	testutil.AssertStatus(t, h.secondStep(second, codes[3]), 400)

	renewed := recoveryCodes(t, h.post("/api/v1/auth/two-factor/recovery-codes", access, map[string]any{"password": testPassword, "code": p.next()}))
	third, _ := challenge(t, h.signIn("admin@test.de"))
	testutil.AssertStatus(t, h.secondStep(third, codes[4]), 400)
	tokens(t, h.secondStep(third, renewed[0]))
}

func TestTwoFactor_ChallengeExpiresAndEndsWithThePassword(t *testing.T) {
	h, p := twoFactorHarness(t)
	p.enrol("admin@test.de")
	token, _ := challenge(t, h.signIn("admin@test.de"))
	for _, c := range h.twoFactor.challenges {
		c.ExpiresAt = time.Now().Add(-time.Second)
	}
	testutil.AssertStatus(t, h.secondStep(token, p.next()), 401)
	testutil.AssertStatus(t, h.secondStep("erfunden", p.next()), 401)

	token, _ = challenge(t, h.signIn("admin@test.de"))
	h.userRepo.users[h.adminID].PasswordHash += "x"
	testutil.AssertStatus(t, h.secondStep(token, p.next()), 401)
}

func TestTwoFactor_ChallengeOpensNothingElse(t *testing.T) {
	h, p := twoFactorHarness(t)
	p.enrol("admin@test.de")
	token, _ := challenge(t, h.signIn("admin@test.de"))
	testutil.AssertStatus(t, h.request("GET", "/api/v1/auth/me", token, nil), 401)
	testutil.AssertStatus(t, h.post("/api/v1/auth/refresh", "", map[string]any{"refresh_token": token}), 401)
	testutil.AssertStatus(t, h.post("/api/v1/auth/qr-login", "", map[string]any{"qr_token": token}), 401)
	// Eine Anmeldung mit eingerichtetem zweitem Schritt kann ihn nicht neu einrichten.
	testutil.AssertStatus(t, h.post("/api/v1/auth/login/two-factor/setup", "", map[string]any{"challenge": token}), 401)
	testutil.AssertStatus(t, h.post("/api/v1/auth/login/two-factor/enable", "", map[string]any{"challenge": token, "code": p.next()}), 401)
}

func TestTwoFactor_GuessingIsLimited(t *testing.T) {
	h, p := twoFactorHarness(t)
	_, _, codes := p.enrol("admin@test.de")
	const office, stranger = "203.0.113.7", "198.51.100.9"
	from := func(address, path string, body map[string]any) *httptest.ResponseRecorder {
		req := testutil.NewJSONRequest("POST", path, body)
		req.RemoteAddr = "172.18.0.2:4000"
		req.Header.Set("X-Forwarded-For", address)
		return h.do(req)
	}
	login := map[string]any{"email": "admin@test.de", "password": testPassword, "tenant_slug": "firma", "two_factor": true}
	begin := func(address string) string {
		token, _ := challenge(t, from(address, "/api/v1/auth/login", login))
		return token
	}
	step := func(address, token, code string) *httptest.ResponseRecorder {
		return from(address, "/api/v1/auth/login/two-factor", map[string]any{"challenge": token, "code": code})
	}
	wrong := func() string { return p.codeAt(p.now.Add(time.Hour)) }
	tokens(t, step(office, begin(office), p.next()))

	// Ein Fremder mit dem richtigen Passwort: fünf Versuche, dann ist seine Adresse gesperrt.
	token := begin(stranger)
	for range 5 {
		testutil.AssertStatus(t, step(stranger, token, wrong()), 400)
	}
	testutil.AssertStatus(t, step(stranger, token, p.next()), 401)
	testutil.AssertStatus(t, from(stranger, "/api/v1/auth/login", login), 403)
	// Die bekannte Adresse kommt weiter hinein.
	tokens(t, step(office, begin(office), p.codeAt(p.now)))

	// Auch von einer bekannten Adresse ist nach zwanzig falschen Codes Schluss ...
	for range 4 {
		token = begin(office)
		for range 5 {
			testutil.AssertStatus(t, step(office, token, wrong()), 400)
		}
	}
	token = begin(office)
	w := step(office, token, p.next())
	testutil.AssertStatus(t, w, 403)
	testutil.AssertBodyContains(t, w, "Wiederherstellungscode")
	// ... aber ein Wiederherstellungscode hilft immer.
	tokens(t, step(office, token, codes[0]))
	tokens(t, step(office, begin(office), p.next()))
}

func TestTwoFactor_PasswordAloneDoesNotResetTheCounter(t *testing.T) {
	h, p := twoFactorHarness(t)
	p.enrol("admin@test.de")
	h.userRepo.users[h.adminID].FailedLogins = 4
	challenge(t, h.signIn("admin@test.de"))
	if h.userRepo.users[h.adminID].FailedLogins != 4 {
		t.Fatal("only a complete sign-in may reset the counter")
	}
}

func TestTwoFactor_ScannerPasswordLoginGetsAReadableHint(t *testing.T) {
	h, p := twoFactorHarness(t)
	p.enrol("admin@test.de")
	app := map[string]any{"email": "admin@test.de", "password": testPassword, "tenant_slug": "firma"}
	w := h.post("/api/v1/auth/login", "", app)
	testutil.AssertStatus(t, w, 403) // kein 401: Darauf würde die App ihre Sitzung erneuern.
	testutil.AssertBodyContains(t, w, "Bitte per QR-Code anmelden")
	if len(h.twoFactor.challenges) != 0 {
		t.Fatal("no challenge for a client that cannot use it")
	}
	app["password"] = "falsch-falsch"
	testutil.AssertBodyNotContains(t, h.post("/api/v1/auth/login", "", app), "QR-Code")
}
