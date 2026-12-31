package domain

import (
	"context"

	"github.com/google/uuid"
)

type NotificationRepository interface {
	Create(ctx context.Context, n *Notification) error
	// CreateOnce stores the notification unless its id already exists; false means it did.
	CreateOnce(ctx context.Context, n *Notification) (bool, error)
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Notification, error)
	List(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, filter NotificationFilter) ([]*Notification, int64, error)
	UnreadCount(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error)
	MarkAsRead(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, userID uuid.UUID) error
	MarkAllRead(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error)
}

type NotificationPreferenceRepository interface {
	List(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) ([]*NotificationPreference, error)
	Upsert(ctx context.Context, pref *NotificationPreference) error
	// EnabledFor lists explicitly enabled preferences of all users of a tenant.
	EnabledFor(ctx context.Context, tenantID uuid.UUID, prefType, channel string) ([]*NotificationPreference, error)
	// CompanyOff nennt die Arten, die eine Firma für alle abgeschaltet hat.
	CompanyOff(ctx context.Context, tenantID uuid.UUID) ([]string, error)
	SetCompany(ctx context.Context, tenantID, actorID uuid.UUID, pref CompanyPreference) error
	// Unsubscribed nennt die Benutzer, die eine Art selbst abgeschaltet haben.
	Unsubscribed(ctx context.Context, tenantID uuid.UUID, prefType, channel string) ([]uuid.UUID, error)
}

// RecipientDirectory kennt die aktiven Benutzer einer Firma und ihre Rollen.
type RecipientDirectory interface {
	Recipients(ctx context.Context, tenantID uuid.UUID, roles []string) ([]uuid.UUID, error)
}
