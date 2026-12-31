package peer

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	stderrors "errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const sealPurpose = "federation-identity:v1"

// identity is one company of this installation. The private key stays sealed
// until the moment it signs.
type identity struct {
	TenantID   uuid.UUID
	InstanceID uuid.UUID
	PublicKey  ed25519.PublicKey
	sealed     []byte
	Name       string
	Address    *string // nil: PUBLIC_APP_URL, "": cannot be reached
}

const identityColumns = `i.tenant_id, i.instance_id, i.public_key, i.private_key_sealed, i.display_name, i.address`

func (i *identity) fields() []any {
	return []any{&i.TenantID, &i.InstanceID, &i.PublicKey, &i.sealed, &i.Name, &i.Address}
}

func findIdentity(ctx context.Context, db database.DBTX, tenant uuid.UUID) (*identity, error) {
	found := &identity{}
	err := db.QueryRow(ctx, `SELECT `+identityColumns+` FROM federation_identities i WHERE i.tenant_id = $1`, tenant).Scan(found.fields()...)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("peer: read identity: %w", err)
	}
	return found, nil
}

// identity returns the identity of a company and creates it on first use.
func (l *Link) identity(ctx context.Context, tenant uuid.UUID) (*identity, error) {
	if l.codec == nil {
		return nil, ErrNoEncryptionKey
	}
	found, err := findIdentity(ctx, l.pool, tenant)
	if err != nil || found != nil {
		return found, err
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("peer: generate key: %w", err)
	}
	sealed, err := l.codec.Seal(tenant, sealPurpose, private.Seed())
	if err != nil {
		return nil, fmt.Errorf("peer: seal key: %w", err)
	}
	// Two simultaneous first uses end with one identity.
	if _, err = l.pool.Exec(ctx, `
		INSERT INTO federation_identities (tenant_id, instance_id, public_key, private_key_sealed)
		VALUES ($1, $2, $3, $4) ON CONFLICT (tenant_id) DO NOTHING`, tenant, uuid.New(), []byte(public), sealed); err != nil {
		return nil, fmt.Errorf("peer: store identity: %w", err)
	}
	found, err = findIdentity(ctx, l.pool, tenant)
	if err == nil && found == nil {
		err = stderrors.New("peer: identity vanished")
	}
	return found, err
}

func (l *Link) privateKey(own *identity) (ed25519.PrivateKey, error) {
	if l.codec == nil {
		return nil, ErrNoEncryptionKey
	}
	seed, err := l.codec.Open(own.TenantID, sealPurpose, own.sealed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, ErrIdentityLocked
	}
	key := ed25519.NewKeyFromSeed(seed)
	if !bytes.Equal(key.Public().(ed25519.PublicKey), own.PublicKey) {
		return nil, ErrIdentityLocked
	}
	return key, nil
}

func (l *Link) signer(own *identity) (signer, error) {
	key, err := l.privateKey(own)
	if err != nil {
		return nil, err
	}
	return func(text []byte, header http.Header) {
		header.Set(headerSignature, encodeBytes(ed25519.Sign(key, text)))
	}, nil
}

// address is where partners reach this company, or "" if they cannot.
func (l *Link) address(own *identity) string {
	if own.Address == nil {
		return l.defaultAddress
	}
	address, _ := l.client.normalizeAddress(*own.Address)
	return address
}

// Profile is the own side as shown in the settings.
type Profile struct {
	Name           string `json:"name"`
	Address        string `json:"address"`                  // effective, "" = cannot be reached
	AddressMode    string `json:"address_mode"`             // default, custom or none
	DefaultAddress string `json:"default_address"`          // from PUBLIC_APP_URL, "" if unusable
	Problem        string `json:"problem" translate:"true"` // why connecting is impossible
	CanReset       bool   `json:"can_reset"`                // the key is lost, only a restart helps
}

const (
	addressDefault = "default"
	addressCustom  = "custom"
	addressNone    = "none"
)

// Profile returns the own name and address. It creates nothing.
func (l *Link) Profile(ctx context.Context, tenant uuid.UUID) (*Profile, error) {
	profile := &Profile{Address: l.defaultAddress, AddressMode: addressDefault, DefaultAddress: l.defaultAddress}
	own, err := findIdentity(ctx, l.pool, tenant)
	if err != nil {
		return nil, err
	}
	if own != nil {
		profile.Name, profile.Address = own.Name, l.address(own)
		if own.Address != nil && *own.Address == "" {
			profile.AddressMode = addressNone
		} else if own.Address != nil {
			profile.AddressMode = addressCustom
		}
	}
	if l.codec == nil {
		profile.Problem = ErrNoEncryptionKey.Message
	} else if own != nil {
		if _, err := l.privateKey(own); err != nil {
			profile.Problem, profile.CanReset = ErrIdentityLocked.Message, true
		}
	}
	return profile, nil
}

// ProfileInput is what an administrator may change.
type ProfileInput struct {
	Name        string `json:"name"`
	AddressMode string `json:"address_mode"`
	Address     string `json:"address"`
}

// SaveProfile stores name and address and tells all connected partners.
func (l *Link) SaveProfile(ctx context.Context, tenant uuid.UUID, input ProfileInput) (*Profile, error) {
	name := cleanText(input.Name, 256)
	if name == "" || len([]rune(name)) > 255 {
		return nil, ErrNameRequired
	}
	var address *string
	switch input.AddressMode {
	case addressDefault:
	case addressNone:
		address = new(string)
	case addressCustom:
		normalized, ok := l.client.normalizeAddress(input.Address)
		if !ok {
			return nil, ErrInvalidAddress
		}
		address = &normalized
	default:
		return nil, errors.ErrBadRequest
	}
	if _, err := l.identity(ctx, tenant); err != nil {
		return nil, err
	}
	err := database.WithTx(ctx, l.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE federation_identities SET display_name = $2, address = $3, updated_at = NOW() WHERE tenant_id = $1`, tenant, name, address); err != nil {
			return fmt.Errorf("peer: save profile: %w", err)
		}
		own, err := findIdentity(ctx, tx, tenant)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT c.partner_id FROM federation_connections c JOIN federation_partners p ON p.id = c.partner_id
			WHERE c.tenant_id = $1 AND c.disconnected_at IS NULL AND p.status = 'active' ORDER BY c.partner_id`, tenant)
		if err != nil {
			return fmt.Errorf("peer: list connections: %w", err)
		}
		partners, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return fmt.Errorf("peer: list connections: %w", err)
		}
		for _, id := range partners {
			if _, err := l.Send(ctx, tx, Partner{TenantID: tenant, ID: id}, kindProfile, l.profileFor(own)); err != nil && !errors.Is(err, ErrNotConnected) {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return l.Profile(ctx, tenant)
}

// ResetIdentity starts over after the encryption key was lost. All connections
// end; without the old key the partners cannot be told.
func (l *Link) ResetIdentity(ctx context.Context, tenant uuid.UUID) (*Profile, error) {
	if l.codec == nil {
		return nil, ErrNoEncryptionKey
	}
	err := database.WithTx(ctx, l.pool, func(tx pgx.Tx) error {
		own, err := findIdentity(ctx, tx, tenant)
		if err != nil || own == nil {
			return err
		}
		if _, err := l.privateKey(own); err == nil {
			return ErrIdentityUsable
		}
		rows, err := tx.Query(ctx, `SELECT partner_id FROM federation_connections WHERE tenant_id = $1 AND disconnected_at IS NULL ORDER BY partner_id FOR UPDATE`, tenant)
		if err != nil {
			return err
		}
		partners, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range partners {
			if err := endConnection(ctx, tx, id, byUs); err != nil {
				return err
			}
		}
		batch := &pgx.Batch{}
		batch.Queue(`UPDATE federation_invitations SET revoked_at = NOW() WHERE tenant_id = $1 AND used_at IS NULL AND revoked_at IS NULL`, tenant)
		batch.Queue(`DELETE FROM federation_farewells WHERE tenant_id = $1`, tenant)
		// Name and address stay, only the key and the instance id are new.
		batch.Queue(`UPDATE federation_identities SET instance_id = gen_random_uuid(), updated_at = NOW() WHERE tenant_id = $1`, tenant)
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		sealed, err := l.codec.Seal(tenant, sealPurpose, private.Seed())
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE federation_identities SET public_key = $2, private_key_sealed = $3 WHERE tenant_id = $1`, tenant, []byte(public), sealed)
		return err
	})
	if err != nil {
		return nil, err
	}
	return l.Profile(ctx, tenant)
}
