package application

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockNotificationRepo struct {
	createFn      func(ctx context.Context, n *domain.Notification) error
	getByIDFn     func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Notification, error)
	listFn        func(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, f domain.NotificationFilter) ([]*domain.Notification, int64, error)
	unreadCountFn func(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error)
	markAsReadFn  func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, userID uuid.UUID) error
	markAllReadFn func(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error)
}

func (m *mockNotificationRepo) CreateOnce(ctx context.Context, n *domain.Notification) (bool, error) {
	return true, m.Create(ctx, n)
}

func (m *mockNotificationRepo) Create(ctx context.Context, n *domain.Notification) error {
	if m.createFn != nil {
		return m.createFn(ctx, n)
	}
	return nil
}
func (m *mockNotificationRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Notification, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Notification{ID: id, TenantID: tenantID}, nil
}
func (m *mockNotificationRepo) List(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, f domain.NotificationFilter) ([]*domain.Notification, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, userID, f)
	}
	return nil, 0, nil
}
func (m *mockNotificationRepo) UnreadCount(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error) {
	if m.unreadCountFn != nil {
		return m.unreadCountFn(ctx, tenantID, userID)
	}
	return 0, nil
}
func (m *mockNotificationRepo) MarkAsRead(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, userID uuid.UUID) error {
	if m.markAsReadFn != nil {
		return m.markAsReadFn(ctx, id, tenantID, userID)
	}
	return nil
}
func (m *mockNotificationRepo) MarkAllRead(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error) {
	if m.markAllReadFn != nil {
		return m.markAllReadFn(ctx, tenantID, userID)
	}
	return 0, nil
}

var (
	notifTenantID = uuid.New()
	notifCtx      = context.Background()
)

func TestNotificationService_Create_Success(t *testing.T) {
	svc := NewNotificationService(&mockNotificationRepo{}, zerolog.Nop())
	n, err := svc.Create(notifCtx, notifTenantID, CreateNotificationRequest{
		UserID: uuid.New(),
		Type:   "info",
		Title:  "Test Notification",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if n.Title != "Test Notification" {
		t.Errorf("expected title 'Test Notification', got %q", n.Title)
	}
}

func TestNotificationService_Create_EmptyTitle(t *testing.T) {
	svc := NewNotificationService(&mockNotificationRepo{}, zerolog.Nop())
	_, err := svc.Create(notifCtx, notifTenantID, CreateNotificationRequest{
		UserID: uuid.New(),
		Type:   "info",
	})
	if err == nil {
		t.Fatal("expected error for empty title")
	}
}

func TestNotificationService_Create_EmptyType(t *testing.T) {
	svc := NewNotificationService(&mockNotificationRepo{}, zerolog.Nop())
	_, err := svc.Create(notifCtx, notifTenantID, CreateNotificationRequest{
		UserID: uuid.New(),
		Title:  "Test",
	})
	if err == nil {
		t.Fatal("expected error for empty type")
	}
}

func TestNotificationService_MarkAsRead(t *testing.T) {
	svc := NewNotificationService(&mockNotificationRepo{}, zerolog.Nop())
	err := svc.MarkAsRead(notifCtx, uuid.New(), notifTenantID, uuid.New())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestNotificationService_MarkAllRead(t *testing.T) {
	svc := NewNotificationService(&mockNotificationRepo{}, zerolog.Nop())
	_, err := svc.MarkAllRead(notifCtx, notifTenantID, uuid.New())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestNotificationService_UnreadCount(t *testing.T) {
	repo := &mockNotificationRepo{
		unreadCountFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID) (int64, error) { return 5, nil },
	}
	svc := NewNotificationService(repo, zerolog.Nop())
	count, err := svc.UnreadCount(notifCtx, notifTenantID, uuid.New())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if count != 5 {
		t.Errorf("expected count 5, got %d", count)
	}
}
