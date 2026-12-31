package peer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	stderrors "errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/netguard"
)

const dialTimeout = 8 * time.Second

// Networks opened by FEDERATION_ALLOW_PRIVATE. Link-local addresses stay closed,
// because cloud providers serve credentials there.
const privateNetworks = "10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,100.64.0.0/10,127.0.0.0/8,::1/128,fc00::/7"

// client talks to addresses that a partner may have chosen. It never follows
// redirects, uses no proxy and checks the resolved address before connecting.
type client struct {
	http         *http.Client
	public       *netguard.Guard
	allowPrivate bool
}

func newClient(allowPrivate bool) (*client, error) {
	public, err := netguard.New("", dialTimeout)
	if err != nil {
		return nil, err
	}
	guard := public
	if allowPrivate {
		if guard, err = netguard.New(privateNetworks, dialTimeout); err != nil {
			return nil, err
		}
	}
	c := &client{public: public, allowPrivate: allowPrivate}
	c.http = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext:            guard.DialContext,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    dialTimeout,
			DisableCompression:     true,
			MaxResponseHeaderBytes: 64 << 10,
			MaxIdleConnsPerHost:    2,
			IdleConnTimeout:        30 * time.Second,
		},
	}
	return c, nil
}

// normalizeAddress accepts an origin such as https://lager.example.de and
// returns it in one spelling; ok is false for everything that cannot be used.
func (c *client) normalizeAddress(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil || len(raw) > 300 || parsed.Host == "" || parsed.User != nil || parsed.Opaque != "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", false
	}
	scheme, host := strings.ToLower(parsed.Scheme), strings.ToLower(parsed.Hostname())
	if host == "" || strings.ContainsAny(host, " %\\\"'<>") || (scheme != "https" && !(scheme == "http" && c.allowPrivate)) {
		return "", false
	}
	if port := parsed.Port(); port != "" {
		if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
			return "", false
		}
	}
	addr, err := netip.ParseAddr(host)
	switch {
	case err != nil:
		if !c.allowPrivate && (!strings.Contains(host, ".") || localName(host)) {
			return "", false
		}
	case scheme == "http" && c.public.Allowed(addr):
		return "", false // unencrypted only inside the own network
	case !c.allowPrivate && !c.public.Allowed(addr):
		return "", false
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := parsed.Port(); port != "" {
		host += ":" + port
	}
	return scheme + "://" + host, true
}

func localName(host string) bool {
	for _, suffix := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa", ".fritz.box"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

// target is the installation a request goes to.
type target struct {
	instance uuid.UUID
	key      ed25519.PublicKey
	address  string
}

// signer adds the signatures of the sending side.
type signer func(text []byte, header http.Header)

// post sends one signed request and returns the answer only if it was signed by
// the target for exactly this request.
func (c *client) post(ctx context.Context, now time.Time, sender uuid.UUID, to target, path string, body any, sign signer) (*reply, error) {
	address, ok := c.normalizeAddress(to.address)
	if !ok {
		return nil, &linkError{text: c.addressProblem(to.address)}
	}
	raw, err := encode(body)
	if err != nil {
		return nil, err
	}
	head := envelope{method: http.MethodPost, path: pathPrefix + path, seconds: now.Unix(), nonce: newNonce(), sender: sender, recipient: to.instance}
	req, err := http.NewRequestWithContext(ctx, head.method, address+head.path, bytes.NewReader(raw))
	if err != nil {
		return nil, &linkError{text: c.addressProblem(to.address), cause: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "CrateDesk")
	head.writeHeaders(req.Header)
	sign(head.signedText(raw), req.Header)

	res, err := c.http.Do(req)
	if err != nil {
		return nil, &linkError{text: transportProblem(err), cause: err}
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return nil, &linkError{text: transportProblem(err), cause: err}
	}
	if len(answer) > maxResponse {
		return nil, &linkError{text: "Die Antwort des Partners ist zu groß.", reached: true}
	}
	text := responseText(res.StatusCode, head.nonce, to.instance, sender, answer)
	if !verify(to.key, text, decodeBytes(res.Header.Get(headerSignature), ed25519.SignatureSize)) {
		return nil, unsignedProblem(res, answer, now)
	}
	parsed := &reply{}
	if err := json.Unmarshal(answer, parsed); err != nil {
		return nil, &linkError{text: "Die Antwort des Partners ist unlesbar. Bitte beide Seiten aktualisieren.", reached: true, cause: err}
	}
	parsed.Text = cleanText(parsed.Text, 500)
	if parsed.Status == statusDisconnected {
		return nil, &linkError{text: "Der Partner hat die Verbindung getrennt.", reached: true, gone: true}
	}
	return parsed, nil
}

func (c *client) addressProblem(address string) string {
	if address == "" {
		return "Keine der beiden Firmen ist von außen erreichbar. Mindestens eine Seite braucht eine https-Adresse."
	}
	if !c.allowPrivate {
		return "Die Adresse " + address + " liegt nicht im Internet oder ist nicht mit https gesichert. Für Verbindungen im eigenen Netz muss auf diesem Server FEDERATION_ALLOW_PRIVATE=true gesetzt sein."
	}
	return "Die Adresse " + address + " kann nicht verwendet werden."
}

func transportProblem(err error) string {
	var dns *net.DNSError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var record tls.RecordHeaderError
	var netErr net.Error
	switch {
	case stderrors.Is(err, netguard.ErrBlocked):
		return "Die Adresse des Partners liegt in einem privaten Netz und ist deshalb gesperrt."
	case stderrors.As(err, &authority), stderrors.As(err, &hostname), stderrors.As(err, &invalid), stderrors.As(err, &record):
		return "Das Sicherheitszertifikat (https) des Partners ist ungültig oder abgelaufen."
	case stderrors.As(err, &dns):
		return "Die Internetadresse des Partners wurde nicht gefunden."
	case stderrors.As(err, &netErr) && netErr.Timeout():
		return "Der Partner hat nicht rechtzeitig geantwortet."
	default:
		return "Der Server des Partners antwortet nicht."
	}
}

// unsignedProblem explains an answer without a valid signature. Anybody on the
// way could have written it, so it is only shown and never changes the connection.
func unsignedProblem(res *http.Response, body []byte, now time.Time) *linkError {
	var plain struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &plain)
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return &linkError{text: "Der Partner nimmt gerade keine weiteren Anfragen an.", reached: true}
	case plain.Error.Code == errVersion.Code:
		return &linkError{text: "Die CrateDesk-Versionen passen nicht zusammen. Der Partner muss aktualisieren.", reached: true}
	case plain.Error.Code == errOffline.Code:
		return &linkError{text: "Auf dem Server des Partners sind Verbindungen nicht eingerichtet.", reached: true}
	case res.StatusCode == http.StatusUnauthorized:
		if date, err := http.ParseTime(res.Header.Get("Date")); err == nil && now.Sub(date).Abs() > clockWindow-time.Minute {
			return &linkError{text: "Die Uhren der beiden Server gehen um mehrere Minuten auseinander. Bitte die Uhrzeit prüfen.", reached: true}
		}
		return &linkError{text: "Der Partner lehnt die Verbindung ab. Vielleicht hat er sie getrennt oder gesperrt.", reached: true}
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return &linkError{text: "Die Adresse des Partners leitet auf eine andere Adresse um. Bitte dort die richtige Adresse eintragen lassen.", reached: true}
	case res.StatusCode >= 500:
		return &linkError{text: "Der Server des Partners meldet eine Störung."}
	default:
		return &linkError{text: "Unter der Adresse des Partners antwortet kein passendes CrateDesk."}
	}
}
