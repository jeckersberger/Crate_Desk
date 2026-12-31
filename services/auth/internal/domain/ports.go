package domain

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// TenantRepository defines persistence operations for tenants.
type TenantRepository interface {
	Create(ctx context.Context, tenant *Tenant) error
	GetByID(ctx context.Context, id uuid.UUID) (*Tenant, error)
	GetBySlug(ctx context.Context, slug string) (*Tenant, error)
	Update(ctx context.Context, tenant *Tenant) error
	SlugExists(ctx context.Context, slug string) (bool, error)
}

// UserRepository defines persistence operations for users.
type UserRepository interface {
	Create(ctx context.Context, user *User) error
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	GetByIDAndTenant(ctx context.Context, id, tenantID uuid.UUID) (*User, error)
	GetByEmail(ctx context.Context, tenantID uuid.UUID, email string) (*User, error)
	List(ctx context.Context, tenantID uuid.UUID, page, perPage int) ([]*User, int64, error)
	// ListNames returns id and display name of the active users, nothing else.
	ListNames(ctx context.Context, tenantID uuid.UUID) ([]UserName, error)
	// Update stores profile fields only; role and activation go through SetAccess.
	Update(ctx context.Context, user *User) error
	// SetAccess changes role and/or activation atomically, refuses to remove the
	// last active administrator and ends sessions when access is reduced.
	SetAccess(ctx context.Context, tenantID, userID uuid.UUID, change AccessChange) error
	// UpdatePassword stores a password chosen by the user.
	UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash string) error
	IncrementFailedLogins(ctx context.Context, userID uuid.UUID) (int, error)
	ResetFailedLogins(ctx context.Context, userID uuid.UUID) error
	LockUntil(ctx context.Context, userID uuid.UUID, lockedUntil time.Time) error
	UpdateLastLogin(ctx context.Context, userID uuid.UUID) error
	CountByTenant(ctx context.Context, tenantID uuid.UUID) (int64, error)
}

// AccessChange describes a change of a user's rights. Nil fields stay as is.
type AccessChange struct {
	Role   *string
	Active *bool
}

// SessionRepository defines persistence operations for sessions.
type SessionRepository interface {
	Create(ctx context.Context, session *Session) error
	GetByTokenHash(ctx context.Context, tokenHash string) (*Session, error)
	Deactivate(ctx context.Context, sessionID uuid.UUID) error
	DeactivateAllForUser(ctx context.Context, userID uuid.UUID) error
	UpdateLastActivity(ctx context.Context, sessionID uuid.UUID) error
	// RotateTokenHash replaces the hash only while the session is active and
	// still carries oldHash. It reports whether the rotation happened.
	RotateTokenHash(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string) (bool, error)
	// KnownAddress reports whether the user signed in from this address since the given time.
	KnownAddress(ctx context.Context, userID uuid.UUID, address string, since time.Time) (bool, error)
	ListActiveForUser(ctx context.Context, userID uuid.UUID) ([]*Session, error)
	// DeactivateForUser ends one session and reports whether it belonged to the user.
	DeactivateForUser(ctx context.Context, userID, sessionID uuid.UUID) (bool, error)
	// DeactivateOthers ends all sessions of the user except keep.
	DeactivateOthers(ctx context.Context, userID, keep uuid.UUID) (int64, error)
	CleanupExpired(ctx context.Context) (int64, error)
}

// TenantConfigRepository defines persistence operations for tenant config.
type TenantConfigRepository interface {
	Get(ctx context.Context, tenantID uuid.UUID, key string) (*TenantConfig, error)
	GetAll(ctx context.Context, tenantID uuid.UUID) ([]*TenantConfig, error)
	Set(ctx context.Context, tenantID uuid.UUID, key string, value json.RawMessage) error
	Delete(ctx context.Context, tenantID uuid.UUID, key string) error
}

// SetupRepository defines persistence operations for system setup state.
type SetupRepository interface {
	GetState(ctx context.Context) (*SetupState, error)
	// ReplaceState stores the state and drops every setup that was not finished.
	ReplaceState(ctx context.Context, state *SetupState) error
	// Complete stores tenant and administrator and closes the setup in one transaction.
	Complete(ctx context.Context, state *SetupState, tenant *Tenant, admin *User) error
}

// InvitationRepository defines persistence operations for invitations.
type InvitationRepository interface {
	Create(ctx context.Context, inv *Invitation) error
	GetByToken(ctx context.Context, token string) (*Invitation, error)
	MarkAccepted(ctx context.Context, id uuid.UUID) error
}

// PasswordResetRepository defines persistence operations for password reset tokens.
type PasswordResetRepository interface {
	Create(ctx context.Context, token *PasswordResetToken) error
	GetByTokenHash(ctx context.Context, tokenHash string) (*PasswordResetToken, error)
	MarkUsed(ctx context.Context, id uuid.UUID) error
}

// QRLoginRepository defines persistence operations for QR login tokens.
type QRLoginRepository interface {
	Create(ctx context.Context, token *QRLoginToken) error
	GetByToken(ctx context.Context, token string) (*QRLoginToken, error)
	GetAnyByToken(ctx context.Context, token string) (*QRLoginToken, error)
	MarkUsed(ctx context.Context, id uuid.UUID) error
	ClaimToken(ctx context.Context, token string) (*QRLoginToken, error)
}
