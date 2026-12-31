package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock: NotificationRepository
// ---------------------------------------------------------------------------

type mockNotificationRepo struct {
	once          map[uuid.UUID]*domain.Notification
	createFn      func(ctx context.Context, n *domain.Notification) error
	getByIDFn     func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Notification, error)
	listFn        func(ctx context.Context, tenantID, userID uuid.UUID, filter domain.NotificationFilter) ([]*domain.Notification, int64, error)
	unreadCountFn func(ctx context.Context, tenantID, userID uuid.UUID) (int64, error)
	markAsReadFn  func(ctx context.Context, id, tenantID, userID uuid.UUID) error
	markAllReadFn func(ctx context.Context, tenantID, userID uuid.UUID) (int64, error)
}

func (m *mockNotificationRepo) Create(ctx context.Context, n *domain.Notification) error {
	if m.createFn != nil {
		return m.createFn(ctx, n)
	}
	return nil
}

func (m *mockNotificationRepo) CreateOnce(_ context.Context, n *domain.Notification) (bool, error) {
	if m.once[n.ID] != nil {
		return false, nil
	}
	if m.once == nil {
		m.once = map[uuid.UUID]*domain.Notification{}
	}
	m.once[n.ID] = n
	return true, nil
}

func (m *mockNotificationRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Notification, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Notification{ID: id, TenantID: tenantID}, nil
}

func (m *mockNotificationRepo) List(ctx context.Context, tenantID, userID uuid.UUID, filter domain.NotificationFilter) ([]*domain.Notification, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, userID, filter)
	}
	return []*domain.Notification{}, 0, nil
}

func (m *mockNotificationRepo) UnreadCount(ctx context.Context, tenantID, userID uuid.UUID) (int64, error) {
	if m.unreadCountFn != nil {
		return m.unreadCountFn(ctx, tenantID, userID)
	}
	return 0, nil
}

func (m *mockNotificationRepo) MarkAsRead(ctx context.Context, id, tenantID, userID uuid.UUID) error {
	if m.markAsReadFn != nil {
		return m.markAsReadFn(ctx, id, tenantID, userID)
	}
	return nil
}

func (m *mockNotificationRepo) MarkAllRead(ctx context.Context, tenantID, userID uuid.UUID) (int64, error) {
	if m.markAllReadFn != nil {
		return m.markAllReadFn(ctx, tenantID, userID)
	}
	return 0, nil
}

// ---------------------------------------------------------------------------
// Mock: NotificationPreferenceRepository
// ---------------------------------------------------------------------------

type mockPreferenceRepo struct {
	listFn   func(ctx context.Context, tenantID, userID uuid.UUID) ([]*domain.NotificationPreference, error)
	upsertFn func(ctx context.Context, pref *domain.NotificationPreference) error
}

func (m *mockPreferenceRepo) List(ctx context.Context, tenantID, userID uuid.UUID) ([]*domain.NotificationPreference, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, userID)
	}
	return []*domain.NotificationPreference{}, nil
}

func (m *mockPreferenceRepo) Upsert(ctx context.Context, pref *domain.NotificationPreference) error {
	if m.upsertFn != nil {
		return m.upsertFn(ctx, pref)
	}
	return nil
}

func (m *mockPreferenceRepo) CompanyOff(context.Context, uuid.UUID) ([]string, error) {
	return nil, nil
}

func (m *mockPreferenceRepo) SetCompany(context.Context, uuid.UUID, uuid.UUID, domain.CompanyPreference) error {
	return nil
}

func (m *mockPreferenceRepo) Unsubscribed(context.Context, uuid.UUID, string, string) ([]uuid.UUID, error) {
	return nil, nil
}

func (m *mockPreferenceRepo) EnabledFor(context.Context, uuid.UUID, string, string) ([]*domain.NotificationPreference, error) {
	return nil, nil
}
