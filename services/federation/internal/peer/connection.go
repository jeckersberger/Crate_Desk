package peer

import (
	"context"
	"crypto/ed25519"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

const (
	byUs      = "us"
	byPartner = "partner"
)

// connection is an active link to a partner.
type connection struct {
	PartnerID    uuid.UUID
	TenantID     uuid.UUID
	ConnectionID uuid.UUID
	PeerInstance uuid.UUID
	PeerKey      ed25519.PublicKey
	PeerAddress  string
	LastSeen     time.Time
	Name         string // as named in the own partner list
}

const connectionColumns = `c.partner_id, c.tenant_id, c.connection_id, c.peer_instance_id, c.peer_public_key, c.peer_address, c.last_seen_at`

func (c *connection) fields() []any {
	return []any{&c.PartnerID, &c.TenantID, &c.ConnectionID, &c.PeerInstance, &c.PeerKey, &c.PeerAddress, &c.LastSeen}
}

func (c *connection) partner() Partner {
	return Partner{TenantID: c.TenantID, ID: c.PartnerID, Name: c.Name}
}

// usable reads the active connection of a partner. suffix may add a row lock.
func usable(ctx context.Context, db database.DBTX, tenant, partner uuid.UUID, suffix string) (*connection, error) {
	found, status, active := &connection{}, "", false
	err := db.QueryRow(ctx, `
		SELECT p.status, p.partner_name, c.disconnected_at IS NULL, `+connectionColumns+`
		FROM federation_partners p JOIN federation_connections c ON c.partner_id = p.id
		WHERE p.id = $1 AND p.tenant_id = $2 `+suffix, partner, tenant).Scan(append([]any{&status, &found.Name, &active}, found.fields()...)...)
	if stderrors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return nil, ErrNotConnected
	}
	if err != nil {
		return nil, fmt.Errorf("peer: read connection: %w", err)
	}
	if status != "active" {
		return nil, ErrPartnerPaused
	}
	return found, nil
}

func (l *Link) connection(ctx context.Context, tenant, partner uuid.UUID) (*connection, error) {
	return usable(ctx, l.pool, tenant, partner, "")
}

// lockConnection keeps the connection from being ended until tx is finished.
// The lock does not block other transactions of the same partner.
func lockConnection(ctx context.Context, tx pgx.Tx, partner Partner) (*connection, error) {
	return usable(ctx, tx, partner.TenantID, partner.ID, "FOR KEY SHARE OF c")
}

// contactWorked notes that a request reached the partner. Problems with the
// message itself stay noted until settle clears them.
func (l *Link) contactWorked(ctx context.Context, conn *connection) error {
	_, err := l.pool.Exec(ctx, `
		UPDATE federation_connections SET last_seen_at = NOW(), reached_at = NOW(), unreachable_since = NULL,
			last_error = CASE WHEN unreachable_since IS NULL THEN last_error ELSE '' END,
			failures = CASE WHEN unreachable_since IS NULL THEN failures ELSE 0 END,
			retry_at = CASE WHEN unreachable_since IS NULL THEN retry_at ELSE NOW() END
		WHERE partner_id = $1 AND connection_id = $2 AND disconnected_at IS NULL
		  AND (reached_at IS NULL OR reached_at < NOW() - INTERVAL '10 seconds' OR unreachable_since IS NOT NULL)`,
		conn.PartnerID, conn.ConnectionID)
	return err
}

// contactFailed notes a failed request and when to try again.
func (l *Link) contactFailed(ctx context.Context, conn *connection, problem *linkError) error {
	if problem.gone {
		return l.endedByPartner(ctx, conn)
	}
	l.logger.Info().Str("partner_id", conn.PartnerID.String()).AnErr("cause", problem.cause).Msg("partner not reached: " + problem.text)
	return l.noteFailure(ctx, conn, problem.text, true)
}

// noteFailure postpones the next delivery. unreachable starts the time shown as
// "not reachable since"; a mere processing problem does not.
func (l *Link) noteFailure(ctx context.Context, conn *connection, text string, unreachable bool) error {
	var failures int
	err := l.pool.QueryRow(ctx, `
		UPDATE federation_connections SET failures = failures + 1, last_error = $3,
			unreachable_since = CASE WHEN $4 THEN COALESCE(unreachable_since, NOW()) END
		WHERE partner_id = $1 AND connection_id = $2 AND disconnected_at IS NULL RETURNING failures`,
		conn.PartnerID, conn.ConnectionID, text, unreachable).Scan(&failures)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil {
		_, err = l.pool.Exec(ctx, `UPDATE federation_connections SET retry_at = NOW() + $3::interval WHERE partner_id = $1 AND connection_id = $2`,
			conn.PartnerID, conn.ConnectionID, l.backoff(failures))
	}
	return err
}

// contacted notes that the partner reached us. For partners without an address
// that is all there is to know; for others it is a reason to try again soon.
func (l *Link) contacted(ctx context.Context, conn *connection) error {
	_, err := l.pool.Exec(ctx, `
		UPDATE federation_connections SET last_seen_at = NOW(),
			unreachable_since = CASE WHEN peer_address <> '' THEN unreachable_since END,
			retry_at = CASE WHEN unreachable_since IS NOT NULL THEN LEAST(retry_at, NOW() + INTERVAL '10 seconds') ELSE retry_at END
		WHERE partner_id = $1 AND connection_id = $2 AND disconnected_at IS NULL
		  AND (last_seen_at < NOW() - INTERVAL '10 seconds' OR unreachable_since IS NOT NULL)`, conn.PartnerID, conn.ConnectionID)
	return err
}

// endConnection drops the partner's key and everything still waiting. The row
// stays as history. The caller holds the row lock.
func endConnection(ctx context.Context, tx pgx.Tx, partner uuid.UUID, by string) error {
	batch := &pgx.Batch{}
	batch.Queue(`
		UPDATE federation_connections SET disconnected_at = NOW(), disconnected_by = $2, peer_public_key = NULL,
			unreachable_since = NULL, last_error = '', failures = 0, send_until = NULL, poll_until = NULL
		WHERE partner_id = $1 AND disconnected_at IS NULL`, partner, by)
	batch.Queue(`UPDATE federation_outbox SET finished_at = NOW(), outcome = 'discarded' WHERE partner_id = $1 AND finished_at IS NULL`, partner)
	batch.Queue(`DELETE FROM federation_questions WHERE partner_id = $1`, partner)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("peer: end connection: %w", err)
	}
	return nil
}

// endedByPartner applies a signed notice that the partner disconnected.
func (l *Link) endedByPartner(ctx context.Context, conn *connection) error {
	return database.WithTx(ctx, l.pool, func(tx pgx.Tx) error {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `SELECT partner_id FROM federation_connections WHERE partner_id = $1 AND connection_id = $2 AND disconnected_at IS NULL FOR UPDATE`,
			conn.PartnerID, conn.ConnectionID).Scan(&id)
		if stderrors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		l.logger.Info().Str("partner_id", id.String()).Msg("partner ended the connection")
		return endConnection(ctx, tx, id, byPartner)
	})
}

// Disconnect ends the connection at once. The partner is told in the background.
func (l *Link) Disconnect(ctx context.Context, tenant, partner uuid.UUID) error {
	return database.WithTx(ctx, l.pool, func(tx pgx.Tx) error {
		conn := &connection{}
		err := tx.QueryRow(ctx, `SELECT `+connectionColumns+` FROM federation_connections c
			WHERE c.partner_id = $1 AND c.tenant_id = $2 AND c.disconnected_at IS NULL FOR UPDATE`, partner, tenant).Scan(conn.fields()...)
		if stderrors.Is(err, pgx.ErrNoRows) {
			return ErrNotConnected
		}
		if err != nil {
			return fmt.Errorf("peer: read connection: %w", err)
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO federation_farewells (tenant_id, peer_instance_id, connection_id, peer_public_key, peer_address, expires_at)
			VALUES ($1, $2, $3, $4, $5, NOW() + INTERVAL '30 days')
			ON CONFLICT (tenant_id, peer_instance_id) DO UPDATE SET connection_id = EXCLUDED.connection_id,
				peer_public_key = EXCLUDED.peer_public_key, peer_address = EXCLUDED.peer_address,
				failures = 0, retry_at = NOW(), expires_at = EXCLUDED.expires_at`,
			tenant, conn.PeerInstance, conn.ConnectionID, []byte(conn.PeerKey), conn.PeerAddress); err != nil {
			return fmt.Errorf("peer: store farewell: %w", err)
		}
		return endConnection(ctx, tx, partner, byUs)
	})
}
