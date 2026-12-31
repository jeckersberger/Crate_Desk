// Package peer connects two CrateDesk installations without a central server.
//
// Each company has an Ed25519 identity. Requests and responses are signed;
// Send, Call and Handle are the interface for everything built on top.
package peer

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// Version is the protocol version sent with every message.
	Version = 1

	pathPrefix  = "/api/v1/federation-peer"
	clockWindow = 5 * time.Minute

	maxBody     = 1 << 20   // one request, as enforced by the router
	maxResponse = 2 << 20   // one response
	maxPayload  = 256 << 10 // payload or answer of one message

	headerVersion   = "X-CrateDesk-Version"
	headerSender    = "X-CrateDesk-Sender"
	headerRecipient = "X-CrateDesk-Recipient"
	headerTime      = "X-CrateDesk-Time"
	headerNonce     = "X-CrateDesk-Nonce"
	headerSignature = "X-CrateDesk-Signature"
	// Only for invitations: public key derived from the secret, and its signature.
	headerInvitation          = "X-CrateDesk-Invitation"
	headerInvitationSignature = "X-CrateDesk-Invitation-Signature"
)

// envelope holds everything besides the body that a request signature covers.
type envelope struct {
	method, path      string
	seconds           int64
	nonce             string
	sender, recipient uuid.UUID
}

// signedText is the exact byte sequence that is signed. No field can contain a
// line break: method and path come from the HTTP parser, the rest is parsed.
func (e envelope) signedText(body []byte) []byte {
	return joinLines("cratedesk-peer-request/1", e.method, e.path, strconv.FormatInt(e.seconds, 10),
		e.nonce, e.sender.String(), e.recipient.String(), digest(body))
}

// responseText binds an answer to the nonce of its request, so an answer can
// neither be altered nor be used for another question.
func responseText(status int, nonce string, sender, recipient uuid.UUID, body []byte) []byte {
	return joinLines("cratedesk-peer-response/1", strconv.Itoa(status), nonce, sender.String(), recipient.String(), digest(body))
}

func joinLines(parts ...string) []byte { return []byte(strings.Join(parts, "\n")) }

func digest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func newNonce() string {
	raw := make([]byte, 18)
	_, _ = rand.Read(raw) // never fails since Go 1.24
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (e envelope) writeHeaders(h http.Header) {
	h.Set(headerVersion, strconv.Itoa(Version))
	h.Set(headerSender, e.sender.String())
	h.Set(headerRecipient, e.recipient.String())
	h.Set(headerTime, strconv.FormatInt(e.seconds, 10))
	h.Set(headerNonce, e.nonce)
}

// parseEnvelope reads the signed headers and rejects every unusual spelling, so
// that the signed text is unambiguous.
func parseEnvelope(r *http.Request) (envelope, bool) {
	e := envelope{method: r.Method, path: r.URL.RequestURI(), nonce: r.Header.Get(headerNonce)}
	var ok bool
	if e.sender, ok = parseID(r.Header.Get(headerSender)); !ok {
		return e, false
	}
	if e.recipient, ok = parseID(r.Header.Get(headerRecipient)); !ok {
		return e, false
	}
	seconds, err := strconv.ParseInt(r.Header.Get(headerTime), 10, 64)
	if err != nil || strconv.FormatInt(seconds, 10) != r.Header.Get(headerTime) {
		return e, false
	}
	e.seconds = seconds
	raw, err := base64.RawURLEncoding.Strict().DecodeString(e.nonce)
	return e, err == nil && len(raw) == 18
}

func parseID(raw string) (uuid.UUID, bool) {
	id, err := uuid.Parse(raw)
	return id, err == nil && id.String() == raw
}

func (e envelope) fresh(now time.Time) bool {
	age := now.Sub(time.Unix(e.seconds, 0))
	return age <= clockWindow && age >= -clockWindow
}

func encodeBytes(raw []byte) string { return base64.StdEncoding.EncodeToString(raw) }

// decodeBytes returns nil unless value is exactly size bytes in base64.
func decodeBytes(value string, size int) []byte {
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) != size {
		return nil
	}
	return raw
}

func verify(key, text, signature []byte) bool {
	return len(key) == ed25519.PublicKeySize && len(signature) == ed25519.SignatureSize && ed25519.Verify(key, text, signature)
}

// encode marshals without HTML escaping, so payloads keep their size.
func encode(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// Message is one durable message or one question on the wire.
type message struct {
	ID      uuid.UUID       `json:"id"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

const (
	statusOK           = "ok"
	statusRejected     = "rejected"     // refused for good, repeating is useless
	statusFailed       = "failed"       // temporary problem, repeat later
	statusUnsupported  = "unsupported"  // unknown kind, the receiver needs an update
	statusDisconnected = "disconnected" // the connection was ended
)

// reply is the signed body of every answer.
type reply struct {
	Status    string          `json:"status"`
	Text      string          `json:"text,omitempty"`
	Answer    json.RawMessage `json:"answer,omitempty"`
	Messages  []message       `json:"messages,omitempty"`
	Questions []message       `json:"questions,omitempty"`
}

// result reports what happened to a message or question that was picked up by polling.
type result struct {
	ID uuid.UUID `json:"id"`
	reply
}

type pollRequest struct {
	Results []result `json:"results,omitempty"` // of messages
	Answers []result `json:"answers,omitempty"` // of questions
}

// cleanText makes text of the other side safe to store and display.
func cleanText(text string, limit int) string {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r < ' ', r >= 0x7f && r < 0xa0, r == 0xfffd, r >= 0x2028 && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return ' '
		case r == 0x200b, r == 0x200e, r == 0x200f, r == 0x2060, r == 0xfeff:
			return -1 // invisible, would make two names look the same
		}
		return r
	}, text))
	if runes := []rune(text); len(runes) > limit {
		text = strings.TrimSpace(string(runes[:limit]))
	}
	return text
}
