package peer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

const (
	invitationDays = 7
	maxInvitations = 20
)

// Invitation is an open invitation. Code is only filled right after creating it.
type Invitation struct {
	ID          uuid.UUID  `json:"id"`
	PartnerID   *uuid.UUID `json:"partner_id"`
	PartnerName string     `json:"partner_name"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	Code        string     `json:"code,omitempty"`
}

// ready returns the identity if it is complete enough to introduce itself.
func (l *Link) ready(ctx context.Context, tenant uuid.UUID) (*identity, error) {
	own, err := l.identity(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if _, err = l.privateKey(own); err != nil {
		return nil, err
	}
	if own.Name == "" {
		return nil, ErrNameRequired
	}
	return own, nil
}

// Invite creates a single-use code. partner names the partner record to connect;
// without it a new one is created when the code is redeemed.
func (l *Link) Invite(ctx context.Context, tenant, user uuid.UUID, partner *uuid.UUID) (*Invitation, error) {
	own, err := l.ready(ctx, tenant)
	if err != nil {
		return nil, err
	}
	address := l.address(own)
	if address == "" {
		return nil, ErrNoAddress
	}
	code := invitationCode{Instance: own.InstanceID, PublicKey: own.PublicKey, Secret: newSecret(), Address: address}
	key, err := invitationKey(code.Secret)
	if err != nil {
		return nil, err
	}
	created := &Invitation{PartnerID: partner, Code: code.String()}
	err = database.WithTx(ctx, l.pool, func(tx pgx.Tx) error {
		if partner != nil {
			if created.PartnerName, err = freePartner(ctx, tx, tenant, *partner); err != nil {
				return err
			}
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM federation_invitations i WHERE `+openInvitation, tenant).Scan(&open); err != nil {
			return err
		}
		if open >= maxInvitations {
			return ErrTooManyInvites
		}
		return tx.QueryRow(ctx, `
			INSERT INTO federation_invitations (tenant_id, partner_id, verify_key, created_by, expires_at)
			VALUES ($1, $2, $3, $4, NOW() + make_interval(days => $5)) RETURNING id, created_at, expires_at`,
			tenant, partner, []byte(key.Public().(ed25519.PublicKey)), user, invitationDays).Scan(&created.ID, &created.CreatedAt, &created.ExpiresAt)
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

const openInvitation = `i.tenant_id = $1 AND i.used_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > NOW()`

// Invitations lists the open invitations, newest first.
func (l *Link) Invitations(ctx context.Context, tenant uuid.UUID, limit, offset int) ([]*Invitation, int64, error) {
	var total int64
	if err := l.pool.QueryRow(ctx, `SELECT COUNT(*) FROM federation_invitations i WHERE `+openInvitation, tenant).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("peer: count invitations: %w", err)
	}
	rows, err := l.pool.Query(ctx, `
		SELECT i.id, i.partner_id, COALESCE(p.partner_name, ''), i.created_at, i.expires_at
		FROM federation_invitations i LEFT JOIN federation_partners p ON p.id = i.partner_id
		WHERE `+openInvitation+` ORDER BY i.created_at DESC, i.id LIMIT $2 OFFSET $3`, tenant, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("peer: list invitations: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Invitation, error) {
		item := &Invitation{}
		return item, row.Scan(&item.ID, &item.PartnerID, &item.PartnerName, &item.CreatedAt, &item.ExpiresAt)
	})
	return items, total, err
}

// Revoke withdraws an open invitation.
func (l *Link) Revoke(ctx context.Context, tenant, id uuid.UUID) error {
	done, err := l.pool.Exec(ctx, `UPDATE federation_invitations i SET revoked_at = NOW() WHERE `+openInvitation+` AND i.id = $2`, tenant, id)
	if err != nil {
		return fmt.Errorf("peer: revoke invitation: %w", err)
	}
	if done.RowsAffected() == 0 {
		return ErrInviteNotFound
	}
	return nil
}

// introduction is what the two sides tell each other about themselves.
type introduction struct {
	InstanceID   uuid.UUID `json:"instance_id,omitzero"`
	PublicKey    []byte    `json:"public_key,omitempty"`
	ConnectionID uuid.UUID `json:"connection_id,omitzero"`
	Name         string    `json:"name"`
	Address      string    `json:"address"`
}

// Preview is what the invited side sees before it connects.
type Preview struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// Preview asks the inviting side who it is. It does not reveal the own company.
func (l *Link) Preview(ctx context.Context, tenant uuid.UUID, text string) (*Preview, error) {
	code, _, err := l.openCode(ctx, tenant, text)
	if err != nil {
		return nil, err
	}
	about, err := l.redeem(ctx, code, uuid.Nil, "/invitations/preview", struct{}{}, nil)
	if err != nil {
		return nil, err
	}
	return &Preview{Name: about.Name, Address: code.Address}, nil
}

// Connect redeems an invitation. partner names an existing partner record;
// without it a new one is created. Repeating the call after a lost answer is safe.
func (l *Link) Connect(ctx context.Context, tenant uuid.UUID, text string, partner *uuid.UUID) (uuid.UUID, error) {
	code, own, err := l.openCode(ctx, tenant, text)
	if err != nil {
		return uuid.Nil, err
	}
	if own.Name == "" {
		return uuid.Nil, ErrNameRequired
	}
	other := newPeer{Instance: code.Instance, Key: code.PublicKey, Address: code.Address}
	// Find local obstacles first, so the other side does not end up connected alone.
	err = database.WithTx(ctx, l.pool, func(tx pgx.Tx) error { _, err := checkPeer(ctx, tx, tenant, partner, other); return err })
	if err != nil {
		return uuid.Nil, err
	}
	key, err := l.privateKey(own)
	if err != nil {
		return uuid.Nil, err
	}
	about, err := l.redeem(ctx, code, own.InstanceID, "/invitations/accept",
		introduction{InstanceID: own.InstanceID, PublicKey: own.PublicKey, Name: own.Name, Address: l.address(own)}, key)
	if err != nil {
		return uuid.Nil, err
	}
	other.Name, other.ConnectionID = about.Name, about.ConnectionID
	if other.ConnectionID == uuid.Nil {
		return uuid.Nil, ErrUnreachable
	}
	var connected uuid.UUID
	err = database.WithTx(ctx, l.pool, func(tx pgx.Tx) (err error) {
		connected, err = attach(ctx, tx, own, partner, other)
		return err
	})
	return connected, err
}

func (l *Link) openCode(ctx context.Context, tenant uuid.UUID, text string) (invitationCode, *identity, error) {
	code, err := parseCode(text)
	if err != nil {
		return code, nil, err
	}
	own, err := l.identity(ctx, tenant)
	if err != nil {
		return code, nil, err
	}
	if code.Instance == own.InstanceID {
		return code, nil, ErrOwnCode
	}
	return code, own, nil
}

// redeem sends a request that proves the knowledge of the invitation's secret.
func (l *Link) redeem(ctx context.Context, code invitationCode, sender uuid.UUID, path string, body any, own ed25519.PrivateKey) (*introduction, error) {
	proof, err := invitationKey(code.Secret)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	got, err := l.client.post(ctx, l.now(), sender, target{instance: code.Instance, key: code.PublicKey, address: code.Address}, path, body,
		func(text []byte, header http.Header) {
			header.Set(headerInvitation, encodeBytes(proof.Public().(ed25519.PublicKey)))
			header.Set(headerInvitationSignature, encodeBytes(ed25519.Sign(proof, text)))
			if own != nil {
				header.Set(headerSignature, encodeBytes(ed25519.Sign(own, text)))
			}
		})
	if err != nil {
		return nil, userError(err)
	}
	if got.Status != statusOK {
		return nil, refusedInvitation(got.Text)
	}
	about := &introduction{}
	if err := json.Unmarshal(got.Answer, about); err != nil {
		return nil, ErrUnreachable
	}
	if about.Name = cleanText(about.Name, 255); about.Name == "" {
		about.Name = code.Address
	}
	return about, nil
}

// newPeer is the other side of a connection to be made.
type newPeer struct {
	Instance     uuid.UUID
	Key          ed25519.PublicKey
	Name         string
	Address      string
	ConnectionID uuid.UUID
}

// freePartner checks that a partner record can be connected and returns its name.
func freePartner(ctx context.Context, tx pgx.Tx, tenant, partner uuid.UUID) (string, error) {
	var name, status string
	var connected bool
	err := tx.QueryRow(ctx, `
		SELECT p.partner_name, p.status, EXISTS (SELECT 1 FROM federation_connections c WHERE c.partner_id = p.id AND c.disconnected_at IS NULL)
		FROM federation_partners p WHERE p.id = $1 AND p.tenant_id = $2 FOR UPDATE OF p`, partner, tenant).Scan(&name, &status, &connected)
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return "", ErrPartnerNotFound
	case err != nil:
		return "", fmt.Errorf("peer: read partner: %w", err)
	case status != "active":
		return "", ErrPartnerPaused
	case connected:
		return "", ErrPartnerTaken
	}
	return name, nil
}

// checkPeer decides which partner record a peer belongs to; nil means a new one.
func checkPeer(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, partner *uuid.UUID, other newPeer) (*uuid.UUID, error) {
	var existing uuid.UUID
	var key []byte
	var status string
	err := tx.QueryRow(ctx, `
		SELECT c.partner_id, c.peer_public_key, p.status FROM federation_connections c JOIN federation_partners p ON p.id = c.partner_id
		WHERE c.tenant_id = $1 AND c.peer_instance_id = $2 AND c.disconnected_at IS NULL FOR UPDATE OF c`, tenant, other.Instance).Scan(&existing, &key, &status)
	if err != nil && !stderrors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("peer: read connection: %w", err)
	}
	if err == nil {
		switch {
		case !bytes.Equal(key, other.Key):
			return nil, ErrOtherKey // never let somebody take over an instance id
		case status != "active":
			return nil, ErrPartnerPaused
		case partner != nil && *partner != existing:
			return nil, ErrOtherRecord
		}
		return &existing, nil
	}
	if partner == nil {
		return nil, nil
	}
	_, err = freePartner(ctx, tx, tenant, *partner)
	return partner, err
}

// attach stores the connection. An existing connection to the same peer is
// started afresh; messages still waiting there belong to the ended one.
func attach(ctx context.Context, tx pgx.Tx, own *identity, partner *uuid.UUID, other newPeer) (uuid.UUID, error) {
	partner, err := checkPeer(ctx, tx, own.TenantID, partner, other)
	if err != nil {
		return uuid.Nil, err
	}
	number, err := checkCode(own.PublicKey, other.Key, other.ConnectionID)
	if err != nil {
		return uuid.Nil, err
	}
	if partner == nil {
		partner = new(uuid.UUID)
		if err := tx.QueryRow(ctx, `INSERT INTO federation_partners (tenant_id, partner_name, status) VALUES ($1, $2, 'active') RETURNING id`,
			own.TenantID, other.Name).Scan(partner); err != nil {
			return uuid.Nil, fmt.Errorf("peer: create partner: %w", err)
		}
	}
	batch := &pgx.Batch{}
	batch.Queue(`UPDATE federation_outbox SET finished_at = NOW(), outcome = 'discarded' WHERE partner_id = $1 AND finished_at IS NULL AND connection_id <> $2`, *partner, other.ConnectionID)
	batch.Queue(`DELETE FROM federation_farewells WHERE tenant_id = $1 AND peer_instance_id = $2`, own.TenantID, other.Instance)
	batch.Queue(`
		INSERT INTO federation_connections (partner_id, tenant_id, connection_id, peer_instance_id, peer_public_key, peer_name, peer_address, check_code, retry_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW() + INTERVAL '3 seconds')
		ON CONFLICT (partner_id) DO UPDATE SET connection_id = EXCLUDED.connection_id, peer_instance_id = EXCLUDED.peer_instance_id,
			peer_public_key = EXCLUDED.peer_public_key, peer_name = EXCLUDED.peer_name, peer_address = EXCLUDED.peer_address, check_code = EXCLUDED.check_code,
			connected_at = NOW(), disconnected_at = NULL, disconnected_by = '', last_seen_at = NOW(), reached_at = NULL, unreachable_since = NULL,
			last_error = '', failures = 0, retry_at = EXCLUDED.retry_at, send_until = NULL, poll_until = NULL`,
		*partner, own.TenantID, other.ConnectionID, other.Instance, []byte(other.Key), other.Name, other.Address, number)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return uuid.Nil, fmt.Errorf("peer: store connection: %w", err)
	}
	return *partner, nil
}
