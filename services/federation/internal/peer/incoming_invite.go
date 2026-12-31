package peer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

// refusedInvitation is shown to somebody who holds the code but cannot use it.
func refusedInvitation(text string) error {
	if text == "" {
		text = "Der Partner nimmt diese Einladung nicht an."
	}
	return errors.New("INVITATION_REFUSED", text, http.StatusConflict)
}

const (
	inviteRevoked = "Diese Einladung wurde zurückgezogen. Bitte um einen neuen Code bitten."
	inviteExpired = "Diese Einladung ist abgelaufen. Bitte um einen neuen Code bitten."
	inviteUsed    = "Dieser Code wurde schon benutzt. Waren Sie das nicht, rufen Sie die andere Firma bitte an: Sie soll die fremde Verbindung trennen und Ihnen einen neuen Code geben."
	inviteRefused = "Die andere Firma kann diese Einladung gerade nicht annehmen. Bitte dort nachfragen."
	inviteTwice   = "Zu dieser Firma besteht dort noch eine ältere Verbindung. Die andere Firma muss sie zuerst trennen."
)

// invited admits requests that prove the secret of an invitation. Whoever
// cannot prove it learns nothing, not even whether the installation exists.
func (l *Link) invited(next func(*http.Request, *caller, ed25519.PublicKey) reply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		client, factor := middleware.ClientIP(r), 1
		if middleware.SharedAddress(client) {
			factor = 10 // a tunnel or proxy that stands for many people
		}
		if !l.perClient.allow(middleware.ClientNetwork(client), factor, l.now()) {
			w.Header().Set("Retry-After", "600")
			errors.HandleError(w, errTooMany)
			return
		}
		c, ok := l.open(w, r)
		if !ok {
			return
		}
		proof := decodeBytes(r.Header.Get(headerInvitation), ed25519.PublicKeySize)
		own := &identity{}
		err := l.pool.QueryRow(r.Context(), `
			SELECT `+identityColumns+` FROM federation_identities i JOIN federation_invitations v ON v.tenant_id = i.tenant_id
			WHERE i.instance_id = $1 AND v.verify_key = $2`, c.recipient, proof).Scan(own.fields()...)
		if err != nil && !stderrors.Is(err, pgx.ErrNoRows) {
			l.serverError(w, err)
			return
		}
		known := err == nil
		key := ed25519.PublicKey(proof)
		if !known {
			key = nobody
		}
		if !verify(key, c.signedText(c.body), decodeBytes(r.Header.Get(headerInvitationSignature), ed25519.SignatureSize)) || !known {
			errors.HandleError(w, errRejected)
			return
		}
		c.own = own
		if c.key, err = l.privateKey(own); err != nil {
			errors.HandleError(w, errOffline)
			return
		}
		if !l.useNonce(w, r, proof, c.nonce) {
			return
		}
		l.answer(w, c, next(r, c, proof))
	}
}

func (l *Link) servePreview(r *http.Request, c *caller, proof ed25519.PublicKey) reply {
	var body reply
	err := database.WithTx(r.Context(), l.pool, func(tx pgx.Tx) error {
		_, body = l.openInvitation(r.Context(), tx, proof)
		return nil
	})
	if err != nil {
		return reply{Status: statusFailed}
	}
	if body.Status == statusOK || body.Text == inviteUsed {
		// A used code still shows its owner: the redeemer may have missed the answer.
		return l.introduce(c.own, uuid.Nil)
	}
	return body
}

func (l *Link) introduce(own *identity, connectionID uuid.UUID) reply {
	raw, err := encode(introduction{ConnectionID: connectionID, Name: own.Name, Address: l.address(own)})
	if err != nil {
		return reply{Status: statusFailed}
	}
	return reply{Status: statusOK, Answer: raw}
}

type invitationRow struct {
	id, connection *uuid.UUID
	partner        *uuid.UUID
	usedKey        []byte
}

// openInvitation locks the invitation and tells whether it can be redeemed.
func (l *Link) openInvitation(ctx context.Context, tx pgx.Tx, proof ed25519.PublicKey) (*invitationRow, reply) {
	row := &invitationRow{}
	var revoked, used *time.Time
	var expired bool
	err := tx.QueryRow(ctx, `
		SELECT id, partner_id, connection_id, used_public_key, revoked_at, used_at, expires_at <= NOW()
		FROM federation_invitations WHERE verify_key = $1 FOR UPDATE`, []byte(proof)).
		Scan(&row.id, &row.partner, &row.connection, &row.usedKey, &revoked, &used, &expired)
	switch {
	case err != nil:
		l.logger.Error().Err(err).Msg("read invitation")
		return row, reply{Status: statusFailed}
	case revoked != nil:
		return row, reply{Status: statusRejected, Text: inviteRevoked}
	case used != nil:
		return row, reply{Status: statusRejected, Text: inviteUsed}
	case expired:
		return row, reply{Status: statusRejected, Text: inviteExpired}
	}
	return row, reply{Status: statusOK}
}

func (l *Link) serveAccept(r *http.Request, c *caller, proof ed25519.PublicKey) reply {
	var about introduction
	if json.Unmarshal(c.body, &about) != nil || about.InstanceID != c.sender || about.InstanceID == uuid.Nil || about.InstanceID == c.own.InstanceID ||
		!verify(about.PublicKey, c.signedText(c.body), decodeBytes(r.Header.Get(headerSignature), ed25519.SignatureSize)) {
		return reply{Status: statusRejected, Text: inviteRefused}
	}
	other := newPeer{Instance: about.InstanceID, Key: about.PublicKey, Name: cleanText(about.Name, 255), ConnectionID: uuid.New()}
	other.Address, _ = l.client.normalizeAddress(about.Address)
	if other.Name == "" {
		return reply{Status: statusRejected, Text: inviteRefused}
	}
	var body reply
	err := database.WithTx(r.Context(), l.pool, func(tx pgx.Tx) error {
		var row *invitationRow
		if row, body = l.openInvitation(r.Context(), tx, proof); body.Status != statusOK {
			if row.usedKey == nil || !bytes.Equal(row.usedKey, other.Key) {
				return nil
			}
			// The same installation repeats: its first answer was lost.
			var active bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM federation_connections WHERE tenant_id = $1 AND connection_id = $2 AND disconnected_at IS NULL)`,
				c.own.TenantID, row.connection).Scan(&active); err != nil {
				return err
			}
			if active {
				body = l.introduce(c.own, *row.connection)
			}
			return nil
		}
		partner, err := attach(r.Context(), tx, c.own, row.partner, other)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `UPDATE federation_invitations SET used_at = NOW(), used_public_key = $2, connection_id = $3, partner_id = $4 WHERE id = $1`,
			row.id, []byte(other.Key), other.ConnectionID, partner); err != nil {
			return err
		}
		l.logger.Info().Str("partner_id", partner.String()).Msg("partner connected by invitation")
		body = l.introduce(c.own, other.ConnectionID)
		return nil
	})
	var known *errors.AppError
	switch {
	case err == nil:
		return body
	case stderrors.Is(err, ErrOtherKey), stderrors.Is(err, ErrOtherRecord):
		return reply{Status: statusRejected, Text: inviteTwice}
	case stderrors.As(err, &known):
		return reply{Status: statusRejected, Text: inviteRefused}
	default:
		l.logger.Error().Err(err).Msg("accept invitation")
		return reply{Status: statusFailed}
	}
}
