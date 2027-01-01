package application

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock
// ---------------------------------------------------------------------------

type mockReservationRepo struct {
	createFn                    func(ctx context.Context, r *domain.Reservation) error
	getByIDFn                   func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Reservation, error)
	listFn                      func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Reservation, error)
	listByEquipmentAndDateRange func(ctx context.Context, equipmentID uuid.UUID, start, end time.Time) ([]*domain.Reservation, error)
	updateStatusFn              func(ctx context.Context, id, tenantID uuid.UUID, status string) error
}

func (m *mockReservationRepo) Create(ctx context.Context, r *domain.Reservation) error {
	if m.createFn != nil {
		return m.createFn(ctx, r)
	}
	return nil
}
func (m *mockReservationRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Reservation, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Reservation{ID: id}, nil
}
func (m *mockReservationRepo) List(ctx context.Context, tenantID uuid.UUID, _, _ *uuid.UUID) ([]*domain.Reservation, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}
func (m *mockReservationRepo) ListByEquipmentAndDateRange(ctx context.Context, equipmentID uuid.UUID, start, end time.Time) ([]*domain.Reservation, error) {
	if m.listByEquipmentAndDateRange != nil {
		return m.listByEquipmentAndDateRange(ctx, equipmentID, start, end)
	}
	return nil, nil
}
func (m *mockReservationRepo) UpdateStatus(ctx context.Context, id, tenantID uuid.UUID, status string) error {
	if m.updateStatusFn != nil {
		return m.updateStatusFn(ctx, id, tenantID, status)
	}
	return nil
}

func newTestReservationService(rr *mockReservationRepo, pr *mockProjectRepo) *ReservationService {
	return NewReservationService(rr, pr, zerolog.Nop())
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestReservationService_Create_Success(t *testing.T) {
	svc := newTestReservationService(&mockReservationRepo{}, &mockProjectRepo{})

	r, err := svc.Create(testCtx, testTenantID, CreateReservationRequest{
		ProjectID:   uuid.New(),
		EquipmentID: uuid.New(),
		Quantity:    3,
		StartDate:   "2025-07-01",
		EndDate:     "2025-07-15",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if r.Quantity != 3 {
		t.Errorf("expected quantity 3, got %d", r.Quantity)
	}
	if r.Status != domain.ReservationStatusPending {
		t.Errorf("expected status pending, got %q", r.Status)
	}
}

func TestReservationService_Create_EndBeforeStart(t *testing.T) {
	svc := newTestReservationService(&mockReservationRepo{}, &mockProjectRepo{})

	_, err := svc.Create(testCtx, testTenantID, CreateReservationRequest{
		ProjectID:   uuid.New(),
		EquipmentID: uuid.New(),
		StartDate:   "2025-07-15",
		EndDate:     "2025-07-01",
	})
	if err == nil {
		t.Fatal("expected error when end date before start date")
	}
}

func TestReservationService_Create_InvalidDate(t *testing.T) {
	svc := newTestReservationService(&mockReservationRepo{}, &mockProjectRepo{})

	_, err := svc.Create(testCtx, testTenantID, CreateReservationRequest{
		ProjectID:   uuid.New(),
		EquipmentID: uuid.New(),
		StartDate:   "bad",
		EndDate:     "2025-07-15",
	})
	if err == nil {
		t.Fatal("expected error for invalid start date")
	}
}

func TestReservationService_Create_DefaultQuantity(t *testing.T) {
	svc := newTestReservationService(&mockReservationRepo{}, &mockProjectRepo{})

	r, err := svc.Create(testCtx, testTenantID, CreateReservationRequest{
		ProjectID:   uuid.New(),
		EquipmentID: uuid.New(),
		Quantity:    0,
		StartDate:   "2025-07-01",
		EndDate:     "2025-07-15",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if r.Quantity != 1 {
		t.Errorf("expected default quantity 1, got %d", r.Quantity)
	}
}

func TestReservationService_Create_ProjectNotFound(t *testing.T) {
	pr := &mockProjectRepo{
		getByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.Project, error) {
			return nil, domain.ErrProjectNotFound
		},
	}
	svc := newTestReservationService(&mockReservationRepo{}, pr)

	_, err := svc.Create(testCtx, testTenantID, CreateReservationRequest{
		ProjectID:   uuid.New(),
		EquipmentID: uuid.New(),
		StartDate:   "2025-07-01",
		EndDate:     "2025-07-15",
	})
	if err == nil {
		t.Fatal("expected error when project not found")
	}
}
