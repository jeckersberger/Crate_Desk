package peer

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"runtime/debug"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const (
	kindCheck   = "peer.check"
	kindProfile = "peer.profile"
)

// errStale: the connection a request came in on no longer exists.
var errStale = stderrors.New("peer: connection ended")

// run executes a handler. The connection stays locked meanwhile, so nothing
// takes effect after somebody disconnected.
func (l *Link) run(ctx context.Context, tx pgx.Tx, conn *connection, m message) (answer any, err error) {
	handler := l.handlers[m.Kind]
	defer func() {
		if cause := recover(); cause != nil { // also runs outside of an HTTP request
			l.logger.Error().Interface("panic", cause).Str("kind", m.Kind).Bytes("stack", debug.Stack()).Msg("handler panicked")
			err = fmt.Errorf("peer: handler panicked")
		}
	}()
	return handler(ctx, tx, conn.partner(), m.Payload)
}

func holdConnection(ctx context.Context, tx pgx.Tx, conn *connection) error {
	current, err := lockConnection(ctx, tx, conn.partner())
	if stderrors.Is(err, ErrNotConnected) || stderrors.Is(err, ErrPartnerPaused) || (err == nil && current.ConnectionID != conn.ConnectionID) {
		return errStale
	}
	return err
}

// receive applies a message exactly once: the receipt and everything the
// handler writes are committed together.
func (l *Link) receive(ctx context.Context, conn *connection, m message) reply {
	if l.handlers[m.Kind] == nil {
		return reply{Status: statusUnsupported}
	}
	if !l.perDay.allow(conn.PartnerID.String(), 1, l.now()) {
		return reply{Status: statusFailed}
	}
	outcome := reply{Status: statusOK}
	receipt := func(tx pgx.Tx, refused bool, note string) (bool, error) {
		done, err := tx.Exec(ctx, `
			INSERT INTO federation_inbox (partner_id, message_id, tenant_id, kind, rejected, note) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT DO NOTHING`, conn.PartnerID, m.ID, conn.TenantID, m.Kind, refused, note)
		return err == nil && done.RowsAffected() == 1, err
	}
	err := database.WithTx(ctx, l.pool, func(tx pgx.Tx) error {
		if err := holdConnection(ctx, tx, conn); err != nil {
			return err
		}
		fresh, err := receipt(tx, false, "")
		if err != nil {
			return err
		}
		if !fresh { // a repetition: tell the first outcome again
			var refused bool
			if err := tx.QueryRow(ctx, `SELECT rejected, note FROM federation_inbox WHERE partner_id = $1 AND message_id = $2`, conn.PartnerID, m.ID).Scan(&refused, &outcome.Text); err != nil {
				return err
			}
			if refused {
				outcome.Status = statusRejected
			}
			return nil
		}
		_, err = l.run(ctx, tx, conn, m)
		return err
	})
	var no *refusal
	if stderrors.As(err, &no) {
		outcome = reply{Status: statusRejected, Text: no.text}
		err = database.WithTx(ctx, l.pool, func(tx pgx.Tx) error { _, err := receipt(tx, true, no.text); return err })
	}
	return l.outcome(err, outcome, m.Kind)
}

// respond answers a question. What the handler writes is kept only if it succeeds.
func (l *Link) respond(ctx context.Context, conn *connection, m message) reply {
	if l.handlers[m.Kind] == nil {
		return reply{Status: statusUnsupported}
	}
	outcome := reply{Status: statusOK}
	err := database.WithTx(ctx, l.pool, func(tx pgx.Tx) error {
		if err := holdConnection(ctx, tx, conn); err != nil {
			return err
		}
		answer, err := l.run(ctx, tx, conn, m)
		if err != nil {
			return err
		}
		outcome.Answer, err = encodePayload(answer)
		return err
	})
	var no *refusal
	if stderrors.As(err, &no) {
		return reply{Status: statusRejected, Text: no.text}
	}
	return l.outcome(err, outcome, m.Kind)
}

// outcome hides technical errors from the partner.
func (l *Link) outcome(err error, good reply, kind string) reply {
	if err == nil {
		return good
	}
	if !stderrors.Is(err, errStale) {
		l.logger.Error().Err(err).Str("kind", kind).Msg("partner message not processed")
	}
	return reply{Status: statusFailed}
}

// profile is exchanged by checks and after changes of the own name or address.
type profile struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	// ReachesYou is false if the sender recently failed to reach the receiver.
	ReachesYou bool `json:"reaches_you"`
}

func (l *Link) profileFor(own *identity) profile {
	return profile{Name: own.Name, Address: l.address(own), ReachesYou: true}
}

func (l *Link) handleProfile(ctx context.Context, tx pgx.Tx, partner Partner, payload json.RawMessage) (any, error) {
	var about profile
	if json.Unmarshal(payload, &about) != nil {
		return nil, Reject("Die Angaben sind unlesbar.")
	}
	return nil, l.applyProfile(ctx, tx, partner.ID, about)
}

func (l *Link) applyProfile(ctx context.Context, db database.DBTX, partner uuid.UUID, about profile) error {
	address, _ := l.client.normalizeAddress(about.Address)
	_, err := db.Exec(ctx, `
		UPDATE federation_connections SET peer_name = COALESCE(NULLIF($2, ''), peer_name), peer_address = $3,
			reached_at = CASE WHEN peer_address = $3 THEN reached_at END
		WHERE partner_id = $1 AND disconnected_at IS NULL AND (peer_name, peer_address) IS DISTINCT FROM ($2, $3)`,
		partner, cleanText(about.Name, 255), address)
	return err
}

// handleCheck answers "are you there" and tells whether the way back works.
func (l *Link) handleCheck(ctx context.Context, tx pgx.Tx, partner Partner, _ json.RawMessage) (any, error) {
	own, err := findIdentity(ctx, tx, partner.TenantID)
	if err != nil || own == nil {
		return nil, stderrors.Join(err, errStale)
	}
	about := l.profileFor(own)
	err = tx.QueryRow(ctx, `SELECT unreachable_since IS NULL FROM federation_connections WHERE partner_id = $1`, partner.ID).Scan(&about.ReachesYou)
	return about, err
}

// CheckResult is the outcome of "Verbindung prüfen".
type CheckResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// Check asks the partner for a sign of life and refreshes its name and address.
func (l *Link) Check(ctx context.Context, tenant, partner uuid.UUID) (*CheckResult, error) {
	var about profile
	err := l.Call(ctx, Partner{TenantID: tenant, ID: partner}, kindCheck, struct{}{}, &about)
	var app *errors.AppError
	if stderrors.As(err, &app) && app.Code == ErrUnreachable.Code {
		return &CheckResult{Message: app.Message}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := l.applyProfile(ctx, l.pool, partner, about); err != nil {
		return nil, err
	}
	// Whoever checks by hand expects waiting messages to leave now.
	if _, err := l.pool.Exec(ctx, `UPDATE federation_connections SET retry_at = NOW() WHERE partner_id = $1 AND retry_at > NOW()`, partner); err != nil {
		return nil, err
	}
	own, err := l.identity(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if !about.ReachesYou && l.address(own) != "" {
		return &CheckResult{Message: "Sie erreichen den Partner, aber der Partner erreicht Sie nicht unter " + l.address(own) + ". Bitte Ihre Adresse unter „Eigene Angaben“ prüfen oder dort „nicht von außen erreichbar“ wählen."}, nil
	}
	return &CheckResult{OK: true, Message: "Die Verbindung funktioniert."}, nil
}
