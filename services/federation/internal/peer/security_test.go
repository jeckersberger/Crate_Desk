package peer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/netguard"
)

// forged builds a request by hand, so that every part can be wrong.
type forged struct {
	head    envelope
	version string
	key     ed25519.PrivateKey
	body    string
	change  func(*http.Request)
}

func (s *side) forge() forged {
	s.t.Helper()
	own, err := s.link.identity(s.t.Context(), s.tenant)
	s.must(err)
	key, err := s.link.privateKey(own)
	s.must(err)
	payload, _ := json.Marshal(message{ID: uuid.New(), Kind: "test.note", Payload: json.RawMessage(`"gefälscht"`)})
	return forged{key: key, body: string(payload), version: "1", head: envelope{method: "POST", path: pathPrefix + "/messages", seconds: time.Now().Unix(), nonce: newNonce(), sender: own.InstanceID}}
}

func (s *side) instance() uuid.UUID {
	own, err := s.link.identity(s.t.Context(), s.tenant)
	s.must(err)
	return own.InstanceID
}

func (f forged) sendTo(t *testing.T, s *side) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(f.head.method, s.server.URL+f.head.path, strings.NewReader(f.body))
	if err != nil {
		t.Fatal(err)
	}
	f.head.writeHeaders(req.Header)
	req.Header.Set(headerVersion, f.version)
	req.Header.Set(headerSignature, encodeBytes(ed25519.Sign(f.key, f.head.signedText([]byte(f.body)))))
	if f.change != nil {
		f.change(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body), res.Header
}

func TestForgedRequestsChangeNothingAndRevealNothing(t *testing.T) {
	t.Parallel()
	a, b, _, _ := pair(t, true)
	c := newSide(t, "Fremde Firma", true)
	_, strangerKey, _ := ed25519.GenerateKey(rand.Reader)
	good := func() forged { f := b.forge(); f.head.recipient = a.instance(); return f }

	tests := map[string]func() forged{
		"unknown sender":      func() forged { f := good(); f.head.sender = uuid.New(); return f },
		"unknown recipient":   func() forged { f := good(); f.head.recipient = uuid.New(); return f },
		"wrong key":           func() forged { f := good(); f.key = strangerKey; return f },
		"company not invited": func() forged { f := c.forge(); f.head.recipient = a.instance(); return f },
		"too old":             func() forged { f := good(); f.head.seconds -= 301; return f },
		"from the future":     func() forged { f := good(); f.head.seconds += 302; return f },
		"changed body": func() forged {
			f := good()
			f.change = func(r *http.Request) {
				r.Body = io.NopCloser(strings.NewReader(strings.Replace(f.body, "test", "tast", 1)))
			}
			return f
		},
		"changed path": func() forged {
			f := good()
			f.change = func(r *http.Request) { r.URL.Path = pathPrefix + "/call" }
			return f
		},
		"added query": func() forged { f := good(); f.change = func(r *http.Request) { r.URL.RawQuery = "x=1" }; return f },
		"changed recipient": func() forged {
			f := good()
			f.change = func(r *http.Request) { r.Header.Set(headerRecipient, uuid.NewString()) }
			return f
		},
		"changed time": func() forged {
			f := good()
			f.change = func(r *http.Request) { r.Header.Set(headerTime, "+"+r.Header.Get(headerTime)) }
			return f
		},
		"no signature": func() forged {
			f := good()
			f.change = func(r *http.Request) { r.Header.Del(headerSignature) }
			return f
		},
	}
	var first string
	for name, build := range tests {
		status, body, header := build().sendTo(t, a)
		if first == "" {
			first = body
		}
		if status != http.StatusUnauthorized || body != first || header.Get(headerSignature) != "" {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	// A message for one company cannot be passed on to another one.
	toA := good()
	if status, _, _ := toA.sendTo(t, c); status != http.StatusUnauthorized {
		t.Errorf("foreign recipient accepted: %d", status)
	}
	if a.effects()+c.effects() != "" {
		t.Fatal("a forged message took effect")
	}
	// The genuine request works once; the recorded copy does not work again.
	if status, body, _ := toA.sendTo(t, a); status != http.StatusOK || !strings.Contains(body, statusOK) || a.effects() != "gefälscht" {
		t.Fatalf("genuine request: %d %s", status, body)
	}
	if status, body, _ := toA.sendTo(t, a); status != http.StatusUnauthorized || body != first {
		t.Fatalf("replay: %d %s", status, body)
	}
	// The same message signed again is confirmed, but does not act twice.
	toA.head.nonce = newNonce()
	if status, _, _ := toA.sendTo(t, a); status != http.StatusOK || a.effects() != "gefälscht" {
		t.Fatalf("repeated message: %d %s", status, a.effects())
	}
	newer := good()
	newer.version = "2"
	if status, body, _ := newer.sendTo(t, a); status != http.StatusUpgradeRequired || !strings.Contains(body, errVersion.Code) {
		t.Fatalf("newer version: %d %s", status, body)
	}
}

func TestChangedAnswersAreNotBelieved(t *testing.T) {
	t.Parallel()
	a, b, atA, _ := pair(t, true)
	var recorded struct {
		header http.Header
		body   []byte
	}
	record := func(change func(header http.Header, body []byte) []byte) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				inner := httptest.NewRecorder()
				next.ServeHTTP(inner, r)
				body := change(inner.Header(), inner.Body.Bytes())
				for key, values := range inner.Header() {
					w.Header()[key] = values
				}
				_, _ = w.Write(body)
			})
		}
	}
	b.tamper(record(func(header http.Header, body []byte) []byte {
		recorded.header, recorded.body = header.Clone(), bytes.Clone(body)
		return body
	}))
	if answer, err := a.call(atA, "eins"); err != nil || answer != "erhalten: eins" {
		t.Fatalf("%q %v", answer, err)
	}
	b.tamper(record(func(_ http.Header, body []byte) []byte { return bytes.Replace(body, []byte("zwei"), []byte("drei"), 1) }))
	if answer, err := a.call(atA, "zwei"); err == nil {
		t.Fatalf("changed answer accepted: %q", answer)
	}
	b.tamper(record(func(header http.Header, _ []byte) []byte {
		header.Set(headerSignature, recorded.header.Get(headerSignature))
		return recorded.body
	}))
	if answer, err := a.call(atA, "vier"); err == nil {
		t.Fatalf("answer to another question accepted: %q", answer)
	}
	// An unsigned "disconnected" must not end the connection.
	b.tamper(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"disconnected"}`)) })
	})
	if _, err := a.call(atA, "fünf"); err == nil || a.view(atA).State == stateDisconnected {
		t.Fatalf("unsigned goodbye believed: %v", err)
	}
	// Redirects are not followed.
	reached := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer elsewhere.Close()
	b.tamper(func(http.Handler) http.Handler {
		return http.RedirectHandler(elsewhere.URL, http.StatusTemporaryRedirect)
	})
	if _, err := a.call(atA, "sechs"); err == nil || reached || !strings.Contains(err.Error(), "leitet") {
		t.Fatalf("redirect: %v, followed %v", err, reached)
	}
	b.tamper(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, maxResponse+10)) })
	})
	if _, err := a.call(atA, "sieben"); err == nil || !strings.Contains(err.Error(), "zu groß") {
		t.Fatalf("huge answer: %v", err)
	}
}

func TestInvitationRules(t *testing.T) {
	t.Parallel()
	a, b, c := newSide(t, "Licht Süd", true), newSide(t, "Ton Nord", true), newSide(t, "Bild West", true)
	connect := func(s *side, code string) error {
		_, err := s.link.Connect(t.Context(), s.tenant, code, nil)
		return err
	}
	refused := func(what string, err error, text string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), text) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	code := a.invite(nil)
	if a.count(`federation_invitations WHERE position($1::bytea IN verify_key) > 0`, mustParse(t, code).Secret) != 0 {
		t.Fatal("secret is readable in the database")
	}
	preview, err := b.link.Preview(t.Context(), b.tenant, " \n"+strings.ToLower(code[:60])+"\r\n "+code[60:]+" ")
	if err != nil || preview.Name != "Licht Süd" || preview.Address != a.server.URL {
		t.Fatalf("preview %+v %v", preview, err)
	}
	if a.count(`federation_connections`)+b.count(`federation_connections`) != 0 {
		t.Fatal("preview connected")
	}
	refused("own code", connect(a, code), "eigener")
	refused("incomplete code", connect(b, code[:len(code)-3]), "unvollständig")
	refused("newer code", connect(b, strings.Replace(code, "CRATEDESK1", "CRATEDESK2", 1)), "Version")

	// Many simultaneous attempts of two companies end with exactly one connection.
	var wg sync.WaitGroup
	results := make([]error, 12)
	for i := range results {
		wg.Go(func() { results[i] = connect([]*side{b, c}[i%2], code) })
	}
	wg.Wait()
	winners := b.count(`federation_connections`) + c.count(`federation_connections`)
	if a.count(`federation_connections`) != 1 || winners != 1 || a.count(`federation_partners`) != 1 {
		t.Fatalf("%d connections at the inviter, %d at the others: %v", a.count(`federation_connections`), winners, results)
	}
	winner, loser := b, c
	if c.count(`federation_connections`) == 1 {
		winner, loser = c, b
	}
	refused("used code", connect(loser, code), "schon benutzt")
	if err := connect(winner, code); err != nil || winner.count(`federation_partners`) != 1 { // its first answer may have been lost
		t.Fatalf("repetition by the same company: %v", err)
	}

	code = a.invite(nil)
	a.exec(`UPDATE federation_invitations SET expires_at = NOW() - INTERVAL '1 second' WHERE used_at IS NULL`)
	refused("expired code", connect(loser, code), "abgelaufen")
	created, err := a.link.Invite(t.Context(), a.tenant, uuid.New(), nil)
	a.must(err)
	if err := a.link.Revoke(t.Context(), uuid.New(), created.ID); !errors.Is(err, ErrInviteNotFound) {
		t.Fatalf("foreign company revoked: %v", err)
	}
	a.must(a.link.Revoke(t.Context(), a.tenant, created.ID))
	refused("revoked code", connect(loser, created.Code), "zurückgezogen")

	// A guessed secret and a key swapped into the code are worthless.
	forgedCode := mustParse(t, a.invite(nil))
	forgedCode.Secret = newSecret()
	refused("guessed secret", connect(loser, forgedCode.String()), "lehnt")
	swapped := mustParse(t, a.invite(nil))
	swapped.PublicKey, _, _ = ed25519.GenerateKey(rand.Reader)
	refused("swapped key", connect(loser, swapped.String()), "PARTNER_UNREACHABLE")
	if loser.count(`federation_connections`) != 0 {
		t.Fatal("connected with a forged code")
	}
}

func mustParse(t *testing.T, code string) invitationCode {
	t.Helper()
	parsed, err := parseCode(code)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestExistingPartnersAndTakeover(t *testing.T) {
	t.Parallel()
	a, b := newSide(t, "Licht Süd", true), newSide(t, "Ton Nord", true)
	atA, atB := a.addPartner("Ton Nord (Adresse)"), b.addPartner("Licht Süd (Adresse)")
	if _, err := b.link.Connect(t.Context(), b.tenant, a.invite(&atA), &atB); err != nil {
		t.Fatal(err)
	}
	if a.view(atA).State != stateConnected || b.view(atB).State != stateConnected || a.count(`federation_partners`) != 1 {
		t.Fatal("existing records were not connected")
	}
	if _, err := a.link.Invite(t.Context(), a.tenant, uuid.New(), &atA); !errors.Is(err, ErrPartnerTaken) {
		t.Fatalf("second invitation for a connected partner: %v", err)
	}
	foreign := b.addPartner("x")
	if _, err := a.link.Invite(t.Context(), a.tenant, uuid.New(), &foreign); !errors.Is(err, ErrPartnerNotFound) {
		t.Fatalf("foreign partner record: %v", err)
	}
	// Somebody with a fresh code pretends to be the connected company.
	thief := newSide(t, "Dieb", true)
	_, err := thief.link.identity(t.Context(), thief.tenant)
	thief.must(err)
	thief.exec(`UPDATE federation_identities SET instance_id = $1`, b.instance())
	if _, err := thief.link.Connect(t.Context(), thief.tenant, a.invite(nil), nil); err == nil || !strings.Contains(err.Error(), "ältere Verbindung") {
		t.Fatalf("takeover: %v", err)
	}
	if name := a.view(atA).PeerName; name != "Ton Nord" {
		t.Fatalf("connection was changed: %s", name)
	}
	// b disconnected while a was offline and comes back with a new code.
	b.must(b.link.Disconnect(t.Context(), b.tenant, atB))
	a.send(atA, "alt")
	if _, err := b.link.Connect(t.Context(), b.tenant, a.invite(nil), &atB); err != nil {
		t.Fatal(err)
	}
	if a.count(`federation_partners`) != 1 || a.view(atA).Waiting != 0 || b.count(`federation_farewells`) != 0 {
		t.Fatal("reconnecting left something behind")
	}
}

func TestInvitationsAreLimitedPerAddress(t *testing.T) {
	t.Parallel()
	a := newSide(t, "Licht Süd", true)
	limited := false
	for range 10*30 + 1 { // loopback counts as shared address: tenfold
		res, err := http.Post(a.server.URL+pathPrefix+"/invitations/accept", "application/json", nil)
		a.must(err)
		_ = res.Body.Close()
		limited = res.StatusCode == http.StatusTooManyRequests
	}
	if !limited {
		t.Fatal("endless attempts are possible")
	}
}

func TestPollIsHeldAndNoticesDisconnect(t *testing.T) {
	t.Parallel()
	a, b, atA, atB := pair(t, false)
	conn, err := b.link.connection(t.Context(), b.tenant, atB)
	b.must(err)
	start := time.Now()
	got, err := b.link.contact(t.Context(), conn, "/poll", pollRequest{})
	if err != nil || got.Status != statusOK || time.Since(start) < 2400*time.Millisecond {
		t.Fatalf("poll held %s: %+v %v", time.Since(start), got, err) // the server's limits are one second
	}
	go func() { time.Sleep(300 * time.Millisecond); _ = a.link.Disconnect(context.Background(), a.tenant, atA) }()
	start = time.Now()
	if _, err = b.link.contact(t.Context(), conn, "/poll", pollRequest{}); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("poll survived the disconnect: %v", err)
	}
	if _, err = b.link.contact(t.Context(), conn, "/poll", pollRequest{}); !asLinkError(err).gone || b.view(atB).State != stateDisconnected {
		t.Fatalf("reason not told: %v", err)
	}
}

func TestLateGoodbyeDoesNotEndANewConnection(t *testing.T) {
	t.Parallel()
	a, b, atA, atB := pair(t, true)
	f := b.forge()
	f.head.recipient, f.head.path = a.instance(), pathPrefix+"/disconnect"
	f.body = `{"connection_id":"` + uuid.NewString() + `"}` // of an earlier connection
	if status, _, _ := f.sendTo(t, a); status != http.StatusOK || a.view(atA).State != stateConnected {
		t.Fatalf("%d %+v", status, a.view(atA))
	}
	conn, err := b.link.connection(t.Context(), b.tenant, atB)
	b.must(err)
	f.head.nonce, f.body = newNonce(), `{"connection_id":"`+conn.ConnectionID.String()+`"}`
	if status, _, _ := f.sendTo(t, a); status != http.StatusOK || a.view(atA).DisconnectedBy != byPartner {
		t.Fatalf("%d %+v", status, a.view(atA))
	}
}

func TestIdentityIsSealedAndRecoverable(t *testing.T) {
	t.Parallel()
	a, b, atA, _ := pair(t, true)
	own, err := a.link.identity(t.Context(), a.tenant)
	a.must(err)
	key, err := a.link.privateKey(own)
	a.must(err)
	var row string
	a.must(a.pool.QueryRow(t.Context(), `SELECT encode(private_key_sealed, 'hex') FROM federation_identities`).Scan(&row))
	if raw := own.sealed; bytes.Contains(raw, key.Seed()) || len(row) == 0 {
		t.Fatal("private key is readable")
	}
	restart := func(encryptionKey string) *Link {
		cfg := a.cfg
		cfg.EncryptionKey = encryptionKey
		link, err := New(a.pool, cfg, a.link.logger)
		a.must(err)
		return link
	}
	missing := restart("")
	if profile, err := missing.Profile(t.Context(), a.tenant); err != nil || !strings.Contains(profile.Problem, "FEDERATION_ENCRYPTION_KEY") || profile.CanReset {
		t.Fatalf("profile without key: %+v %v", profile, err)
	}
	if _, err := missing.Invite(t.Context(), a.tenant, uuid.New(), nil); !errors.Is(err, ErrNoEncryptionKey) {
		t.Fatalf("invite without key: %v", err)
	}
	changed := restart(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("x"), 32)))
	if _, err := changed.Invite(t.Context(), a.tenant, uuid.New(), nil); !errors.Is(err, ErrIdentityLocked) {
		t.Fatalf("invite with another key: %v", err)
	}
	if _, err := a.link.ResetIdentity(t.Context(), a.tenant); !errors.Is(err, ErrIdentityUsable) {
		t.Fatalf("reset of a working identity: %v", err)
	}
	profile, err := changed.ResetIdentity(t.Context(), a.tenant)
	if err != nil || profile.Problem != "" || profile.Name != "Licht Süd" || a.view(atA).State != stateDisconnected || a.count(`federation_identities WHERE instance_id = $1`, own.InstanceID) != 0 {
		t.Fatalf("reset: %+v %v", profile, err)
	}
	if _, err := changed.Invite(t.Context(), a.tenant, uuid.New(), nil); err != nil {
		t.Fatal(err)
	}
	_ = b
}

func TestOutgoingAddressesAreRestricted(t *testing.T) {
	strict, err := newClient(false)
	if err != nil {
		t.Fatal(err)
	}
	private, err := newClient(true)
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string]string{
		"https://Lager.Example.DE/": "https://lager.example.de", "https://lager.example.de:8443": "https://lager.example.de:8443",
		"http://lager.example.de": "", "https://127.0.0.1": "", "https://192.168.1.5": "", "https://100.64.1.1": "", "https://169.254.169.254": "",
		"https://[::1]": "", "https://[::ffff:10.0.0.1]": "", "https://localhost": "", "https://nas.local": "", "https://postgres": "",
		"https://a@b.example": "", "https://b.example/path": "", "https://b.example?x=1": "", "ftp://b.example": "", "https://b.example:99999": "", "": "",
	} {
		if got, ok := strict.normalizeAddress(address); got != want || ok != (want != "") {
			t.Errorf("strict %q: %q", address, got)
		}
	}
	for address, ok := range map[string]bool{"http://192.168.1.5:8090": true, "http://nas.local": true, "https://10.0.0.1": true, "http://9.9.9.9": false} {
		if _, got := private.normalizeAddress(address); got != ok {
			t.Errorf("private %q: %v", address, got)
		}
	}
	// The resolved address counts, not the name: a public name may point inside.
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("blocked address was reached") }))
	defer server.Close()
	for _, url := range []string{server.URL, strings.Replace(server.URL, "127.0.0.1", "localhost", 1), "https://169.254.169.254/latest", "https://10.0.0.1"} {
		if _, err := strict.http.Get(url); !errors.Is(err, netguard.ErrBlocked) {
			t.Errorf("%s: %v", url, err)
		}
	}
	if _, err := private.http.Get("http://169.254.169.254/latest"); !errors.Is(err, netguard.ErrBlocked) {
		t.Errorf("metadata service: %v", err)
	}
}

func TestCheckCodeIsTheSameOnBothSides(t *testing.T) {
	a, _, _ := ed25519.GenerateKey(rand.Reader)
	b, _, _ := ed25519.GenerateKey(rand.Reader)
	c, _, _ := ed25519.GenerateKey(rand.Reader)
	id := uuid.New()
	one, _ := checkCode(a, b, id)
	two, _ := checkCode(b, a, id)
	otherKey, _ := checkCode(a, c, id)
	otherConnection, _ := checkCode(a, b, uuid.New())
	if one != two || one == otherKey || one == otherConnection || len(one) != 19 {
		t.Fatalf("%q %q %q %q", one, two, otherKey, otherConnection)
	}
}

func TestNamesOfPartnersCannotHideCharacters(t *testing.T) {
	if got := cleanText(" Ton\u200bverleih\u202e\n\ufeffNord\u2028", 255); got != "Tonverleih  Nord" {
		t.Fatalf("%q", got)
	}
}
