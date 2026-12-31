package peer

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	stateConnected    = "connected"
	stateUnreachable  = "unreachable"
	stateDisconnected = "disconnected"
	statePaused       = "paused" // partner record is inactive or blocked
)

// View is the connection of a partner as shown in the partner list.
type View struct {
	ID             uuid.UUID `json:"id"` // of the partner record
	State          string    `json:"state"`
	Since          time.Time `json:"since"` // begin of the state
	CheckCode      string    `json:"check_code"`
	PeerName       string    `json:"peer_name"`
	PeerAddress    string    `json:"peer_address"`
	DisconnectedBy string    `json:"disconnected_by"`
	LastSeenAt     time.Time `json:"last_seen_at"`
	Waiting        int64     `json:"waiting"`
	LastError      string    `json:"last_error" translate:"true"`
}

// Connections lists all connections of a company, including ended ones.
func (l *Link) Connections(ctx context.Context, tenant uuid.UUID, limit, offset int) ([]*View, int64, error) {
	var total int64
	if err := l.pool.QueryRow(ctx, `SELECT COUNT(*) FROM federation_connections WHERE tenant_id = $1`, tenant).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("peer: count connections: %w", err)
	}
	ownAddress := l.defaultAddress
	if own, err := findIdentity(ctx, l.pool, tenant); err != nil {
		return nil, 0, err
	} else if own != nil {
		ownAddress = l.address(own)
	}
	rows, err := l.pool.Query(ctx, `
		SELECT c.partner_id, p.status, c.check_code, c.peer_name, c.peer_address, c.connected_at, c.disconnected_at, c.disconnected_by,
			c.last_seen_at, c.unreachable_since, c.last_error,
			(SELECT COUNT(*) FROM federation_outbox o WHERE o.partner_id = c.partner_id AND o.finished_at IS NULL)
		FROM federation_connections c JOIN federation_partners p ON p.id = c.partner_id
		WHERE c.tenant_id = $1 ORDER BY lower(p.partner_name), c.partner_id LIMIT $2 OFFSET $3`, tenant, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("peer: list connections: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*View, error) {
		v := &View{}
		var status string
		var connected time.Time
		var ended, unreachable *time.Time
		if err := row.Scan(&v.ID, &status, &v.CheckCode, &v.PeerName, &v.PeerAddress, &connected, &ended, &v.DisconnectedBy,
			&v.LastSeenAt, &unreachable, &v.LastError, &v.Waiting); err != nil {
			return nil, err
		}
		v.State, v.Since = stateConnected, connected
		switch {
		case ended != nil:
			v.State, v.Since = stateDisconnected, *ended
		case status != "active":
			v.State = statePaused
		case v.PeerAddress == "" && ownAddress == "":
			v.State, v.Since, v.LastError = stateUnreachable, v.LastSeenAt, l.client.addressProblem("")
		case unreachable != nil:
			v.State, v.Since = stateUnreachable, *unreachable
		case v.PeerAddress == "" && time.Since(v.LastSeenAt) > pollSilence:
			v.State, v.Since = stateUnreachable, v.LastSeenAt
		}
		return v, nil
	})
	return items, total, err
}
