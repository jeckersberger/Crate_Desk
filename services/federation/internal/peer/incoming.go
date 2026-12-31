package peer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Routes adds the public endpoints for partner installations. They need no
// sign-in; every request proves itself by its signature.
func (l *Link) Routes(r chi.Router) {
	r.Route("/api/v1/federation-peer", func(r chi.Router) {
		r.Post("/invitations/preview", l.invited(l.servePreview))
		r.Post("/invitations/accept", l.invited(l.serveAccept))
		r.Post("/messages", l.connected(l.serveMessage))
		r.Post("/call", l.connected(l.serveCall))
		r.Post("/poll", l.connected(l.servePoll))
		r.Post("/disconnect", l.connected(l.serveDisconnect))
	})
}

// caller is a request whose signature was checked.
type caller struct {
	envelope
	own  *identity
	key  ed25519.PrivateKey
	conn *connection
	body []byte
}

// open reads what every request must have. Nothing here depends on whether the
// two installations know each other.
func (l *Link) open(w http.ResponseWriter, r *http.Request) (*caller, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if l.codec == nil {
		errors.HandleError(w, errOffline)
		return nil, false
	}
	if version, err := strconv.Atoi(r.Header.Get(headerVersion)); err == nil && version != Version {
		w.Header().Set(headerVersion, strconv.Itoa(Version))
		errors.HandleError(w, errVersion)
		return nil, false
	}
	head, ok := parseEnvelope(r)
	if !ok || !head.fresh(l.now()) {
		errors.HandleError(w, errRejected)
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		errors.HandleError(w, errRejected)
		return nil, false
	}
	return &caller{envelope: head, body: body}, true
}

// nobody is checked against when no key is known, so that unknown senders cost
// the same time as wrong signatures.
var nobody = make(ed25519.PublicKey, ed25519.PublicKeySize)

// connected admits requests of connected partners.
func (l *Link) connected(next func(http.ResponseWriter, *http.Request, *caller)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := l.open(w, r)
		if !ok {
			return
		}
		key, farewell, err := l.lookup(r.Context(), c)
		if err != nil {
			l.serverError(w, err)
			return
		}
		valid := verify(key, c.signedText(c.body), decodeBytes(r.Header.Get(headerSignature), ed25519.SignatureSize))
		if !valid || (c.conn == nil && !farewell) {
			errors.HandleError(w, errRejected)
			return
		}
		if c.key, err = l.privateKey(c.own); err != nil {
			errors.HandleError(w, errOffline)
			return
		}
		if !l.perPeer.allow(c.sender.String(), 1, l.now()) {
			w.Header().Set("Retry-After", "60")
			errors.HandleError(w, errTooMany)
			return
		}
		if !l.useNonce(w, r, key, c.nonce) {
			return
		}
		if farewell {
			l.answer(w, c, reply{Status: statusDisconnected})
			return
		}
		if err := l.contacted(r.Context(), c.conn); err != nil {
			l.serverError(w, err)
			return
		}
		next(w, r, c)
	}
}

// lookup finds the receiving company and the key of the sender. farewell means
// that the connection was ended and the sender may learn that.
func (l *Link) lookup(ctx context.Context, c *caller) (key ed25519.PublicKey, farewell bool, err error) {
	own, conn := &identity{}, &connection{}
	var partner, connectionID *uuid.UUID
	var status, name, address *string
	var goodbye []byte
	err = l.pool.QueryRow(ctx, `
		SELECT `+identityColumns+`, c.partner_id, c.connection_id, c.peer_public_key, c.peer_address, p.status, p.partner_name, f.peer_public_key
		FROM federation_identities i
		LEFT JOIN federation_connections c ON c.tenant_id = i.tenant_id AND c.peer_instance_id = $2 AND c.disconnected_at IS NULL
		LEFT JOIN federation_partners p ON p.id = c.partner_id
		LEFT JOIN federation_farewells f ON f.tenant_id = i.tenant_id AND f.peer_instance_id = $2 AND f.expires_at > NOW()
		WHERE i.instance_id = $1`, c.recipient, c.sender).
		Scan(append(own.fields(), &partner, &connectionID, &conn.PeerKey, &address, &status, &name, &goodbye)...)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nobody, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	c.own = own
	switch {
	case partner != nil && *status == "active":
		conn.PartnerID, conn.TenantID, conn.ConnectionID, conn.PeerInstance = *partner, own.TenantID, *connectionID, c.sender
		conn.Name, conn.PeerAddress = *name, *address
		c.conn = conn
		return conn.PeerKey, false, nil
	case partner == nil && goodbye != nil:
		return goodbye, true, nil
	default:
		return nobody, false, nil
	}
}

// useNonce accepts every nonce once. It runs after the signature check, so
// strangers cannot fill the table.
func (l *Link) useNonce(w http.ResponseWriter, r *http.Request, signerKey []byte, nonce string) bool {
	done, err := l.pool.Exec(r.Context(), `INSERT INTO federation_nonces (signer, nonce) VALUES ($1, $2) ON CONFLICT DO NOTHING`, signerKey, nonce)
	if err != nil {
		l.serverError(w, err)
		return false
	}
	if done.RowsAffected() == 0 {
		errors.HandleError(w, errRejected)
		return false
	}
	return true
}

func (l *Link) serverError(w http.ResponseWriter, err error) {
	if !stderrors.Is(err, context.Canceled) {
		l.logger.Error().Err(err).Msg("partner request failed")
	}
	errors.HandleError(w, errors.ErrInternal)
}

// answer sends a signed response.
func (l *Link) answer(w http.ResponseWriter, c *caller, body reply) {
	raw, err := encode(body)
	if err != nil {
		l.serverError(w, err)
		return
	}
	w.Header().Set(headerVersion, strconv.Itoa(Version))
	w.Header().Set(headerSignature, encodeBytes(ed25519.Sign(c.key, responseText(http.StatusOK, c.nonce, c.own.InstanceID, c.sender, raw))))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (l *Link) serveMessage(w http.ResponseWriter, r *http.Request, c *caller) {
	l.process(w, r, c, l.receive)
}

func (l *Link) serveCall(w http.ResponseWriter, r *http.Request, c *caller) {
	l.process(w, r, c, l.respond)
}

func (l *Link) process(w http.ResponseWriter, r *http.Request, c *caller, work func(context.Context, *connection, message) reply) {
	var incoming message
	if json.Unmarshal(c.body, &incoming) != nil || !incoming.valid() {
		l.answer(w, c, reply{Status: statusRejected, Text: "Die Nachricht ist unlesbar."})
		return
	}
	release, ok := l.slots.acquire(r.Context(), c.conn.PartnerID)
	if !ok {
		errors.HandleError(w, errTooMany)
		return
	}
	defer release()
	l.answer(w, c, work(r.Context(), c.conn, incoming))
}

func (m message) valid() bool {
	return m.ID != uuid.Nil && len(m.Kind) <= 100 && validKind.MatchString(m.Kind) && len(m.Payload) > 0 && len(m.Payload) <= maxPayload &&
		!bytes.Contains(m.Payload, []byte(`\u0000`)) // PostgreSQL cannot store it in text
}

func (l *Link) serveDisconnect(w http.ResponseWriter, r *http.Request, c *caller) {
	var body struct {
		ConnectionID uuid.UUID `json:"connection_id"`
	}
	// A late notice about an earlier connection must not end the current one.
	if json.Unmarshal(c.body, &body) == nil && body.ConnectionID == c.conn.ConnectionID {
		if err := l.endedByPartner(r.Context(), c.conn); err != nil {
			l.serverError(w, err)
			return
		}
	}
	l.answer(w, c, reply{Status: statusOK})
}
