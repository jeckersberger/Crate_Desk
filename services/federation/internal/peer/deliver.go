package peer

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	parallelPartners = 8
	sendLease        = 60 * time.Second // longer than sendTurn plus one request
	sendTurn         = 30 * time.Second
	// Partners without traffic get a sign of life, so the list shows real states.
	quietTime = 10 * time.Minute
)

// deliverDue starts one delivery per partner that has something waiting. The
// lease in send_until keeps other processes away without holding a transaction
// open during the request; if a process dies, the lease runs out.
func (l *Link) deliverDue(ctx context.Context, running *sync.WaitGroup) error {
	for ctx.Err() == nil {
		conn := &connection{}
		err := l.pool.QueryRow(ctx, `
			UPDATE federation_connections c SET send_until = NOW() + $1::interval
			WHERE c.partner_id = (
				SELECT d.partner_id FROM federation_connections d JOIN federation_partners p ON p.id = d.partner_id
				WHERE d.disconnected_at IS NULL AND p.status = 'active' AND d.peer_address <> '' AND d.retry_at <= NOW()
				  AND (d.send_until IS NULL OR d.send_until < NOW())
				  AND (d.unreachable_since IS NOT NULL OR d.reached_at IS NULL OR d.reached_at < NOW() - INTERVAL '1 hour' OR d.last_seen_at < NOW() - $2::interval
				       OR EXISTS (SELECT 1 FROM federation_outbox o WHERE o.partner_id = d.partner_id AND o.finished_at IS NULL))
				ORDER BY d.retry_at LIMIT 1 FOR NO KEY UPDATE OF d SKIP LOCKED)
			  AND (SELECT COUNT(*) FROM federation_connections WHERE send_until >= NOW()) < $3
			RETURNING `+connectionColumns, sendLease, quietTime, parallelPartners).Scan(conn.fields()...)
		if stderrors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("peer: claim partner: %w", err)
		}
		running.Go(func() { l.deliver(ctx, conn) })
	}
	return nil
}

// deliver sends the waiting messages of one partner in order and stops at the
// first problem.
func (l *Link) deliver(ctx context.Context, conn *connection) {
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := l.pool.Exec(release, `UPDATE federation_connections SET send_until = NULL WHERE partner_id = $1 AND connection_id = $2`, conn.PartnerID, conn.ConnectionID); err != nil {
			l.logger.Warn().Err(err).Msg("release partner")
		}
	}()
	for end, sent := time.Now().Add(sendTurn), false; time.Now().Before(end) && ctx.Err() == nil; sent = true {
		waiting, err := l.waiting(ctx, conn, 1)
		if err != nil {
			l.logger.Warn().Err(err).Msg("read outbox")
			return
		}
		if len(waiting) == 0 {
			if !sent {
				l.signOfLife(ctx, conn)
			}
			return
		}
		turn, cancel := context.WithTimeout(ctx, messageTimeout)
		got, err := l.contact(turn, conn, "/messages", waiting[0])
		cancel()
		if err != nil {
			return // already noted by contact
		}
		if done, err := l.settle(ctx, conn, waiting[0].ID, *got); err != nil || !done {
			if err != nil {
				l.logger.Warn().Err(err).Msg("store delivery")
			}
			return
		}
	}
}

func (l *Link) signOfLife(ctx context.Context, conn *connection) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	got, err := l.contact(ctx, conn, "/call", message{ID: uuid.New(), Kind: kindCheck, Payload: json.RawMessage(`{}`)})
	var about profile
	if err == nil && got.Status == statusOK && json.Unmarshal(got.Answer, &about) == nil {
		if err := l.applyProfile(ctx, l.pool, conn.PartnerID, about); err != nil {
			l.logger.Warn().Err(err).Msg("store partner profile")
		}
	}
}

// maxBatch limits the messages handed out by one poll, in bytes.
const maxBatch = 512 << 10

// waiting returns the oldest undelivered messages if the partner is still
// connected and no pause after a failure is running.
func (l *Link) waiting(ctx context.Context, conn *connection, limit int) ([]message, error) {
	rows, err := l.pool.Query(ctx, `
		SELECT o.id, o.kind, o.payload FROM federation_outbox o
		JOIN federation_connections c ON c.partner_id = o.partner_id AND c.connection_id = o.connection_id AND c.disconnected_at IS NULL AND c.retry_at <= NOW()
		JOIN federation_partners p ON p.id = o.partner_id AND p.status = 'active'
		WHERE o.partner_id = $1 AND o.connection_id = $2 AND o.finished_at IS NULL ORDER BY o.seq LIMIT $3`, conn.PartnerID, conn.ConnectionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []message
	for size := 0; size < maxBatch && rows.Next(); {
		var m message
		if err := rows.Scan(&m.ID, &m.Kind, &m.Payload); err != nil {
			return nil, err
		}
		size += len(m.Payload)
		found = append(found, m)
	}
	return found, rows.Err()
}

// settle stores what the partner did with a message; done means that the next
// one may follow.
func (l *Link) settle(ctx context.Context, conn *connection, id uuid.UUID, got reply) (done bool, err error) {
	finish := func(outcome, note string) error {
		batch := &pgx.Batch{}
		batch.Queue(`
			UPDATE federation_outbox SET finished_at = NOW(), outcome = $4, note = $5
			WHERE id = $1 AND partner_id = $2 AND connection_id = $3 AND finished_at IS NULL`, id, conn.PartnerID, conn.ConnectionID, outcome, note)
		batch.Queue(`
			UPDATE federation_connections SET failures = 0, last_error = '', retry_at = NOW()
			WHERE partner_id = $1 AND connection_id = $2 AND failures > 0 AND unreachable_since IS NULL`, conn.PartnerID, conn.ConnectionID)
		return l.pool.SendBatch(ctx, batch).Close()
	}
	switch got.Status {
	case statusOK:
		return true, finish("delivered", "")
	case statusRejected:
		l.logger.Warn().Str("partner_id", conn.PartnerID.String()).Str("message_id", id.String()).Msg("partner refused a message")
		return true, finish("rejected", cleanText(got.Text, 500))
	case statusUnsupported:
		return false, l.noteFailure(ctx, conn, textUpdate, false)
	default:
		return false, l.noteFailure(ctx, conn, textFailed, false)
	}
}

// sendFarewells tells partners that we ended the connection.
func (l *Link) sendFarewells(ctx context.Context, _ *sync.WaitGroup) error {
	for ctx.Err() == nil {
		conn, failures := &connection{}, 0
		err := l.pool.QueryRow(ctx, `
			UPDATE federation_farewells f SET retry_at = NOW() + INTERVAL '1 minute'
			WHERE (f.tenant_id, f.peer_instance_id) = (
				SELECT tenant_id, peer_instance_id FROM federation_farewells
				WHERE peer_address <> '' AND retry_at <= NOW() AND expires_at > NOW() ORDER BY retry_at LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING tenant_id, peer_instance_id, connection_id, peer_public_key, peer_address, failures`).
			Scan(&conn.TenantID, &conn.PeerInstance, &conn.ConnectionID, &conn.PeerKey, &conn.PeerAddress, &failures)
		if stderrors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("peer: claim farewell: %w", err)
		}
		if err := l.sayFarewell(ctx, conn, failures); err != nil {
			return err
		}
	}
	return nil
}

func (l *Link) sayFarewell(ctx context.Context, conn *connection, failures int) error {
	own, err := l.identity(ctx, conn.TenantID)
	if err != nil {
		return err
	}
	sign, err := l.signer(own)
	if err != nil {
		return err
	}
	turn, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, err = l.client.post(turn, l.now(), own.InstanceID, target{instance: conn.PeerInstance, key: conn.PeerKey, address: conn.PeerAddress},
		"/disconnect", map[string]uuid.UUID{"connection_id": conn.ConnectionID}, sign)
	where := ` WHERE tenant_id = $1 AND peer_instance_id = $2 AND connection_id = $3`
	if err == nil || asLinkError(err).gone { // a signed answer: the partner knows
		_, err = l.pool.Exec(ctx, `DELETE FROM federation_farewells`+where, conn.TenantID, conn.PeerInstance, conn.ConnectionID)
		return err
	}
	_, err = l.pool.Exec(ctx, `UPDATE federation_farewells SET failures = failures + 1, retry_at = NOW() + $4::interval`+where,
		conn.TenantID, conn.PeerInstance, conn.ConnectionID, l.backoff(failures+1))
	return err
}
