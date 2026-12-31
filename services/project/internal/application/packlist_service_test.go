package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func newTestPacklistService(plr *mockPacklistRepo, pr *mockProjectRepo) *PacklistService {
	return NewPacklistService(plr, pr, zerolog.Nop())
}

func TestPacklistService_Create_Success(t *testing.T) {
	svc := newTestPacklistService(&mockPacklistRepo{}, &mockProjectRepo{})
	userID := uuid.New()

	pl, err := svc.Create(testCtx, testTenantID, userID, CreatePacklistRequest{
		ProjectID: uuid.New(),
		Name:      "Main Packlist",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if pl.Name != "Main Packlist" {
		t.Errorf("expected name 'Main Packlist', got %q", pl.Name)
	}
	if pl.Status != domain.PacklistStatusDraft {
		t.Errorf("expected status draft, got %q", pl.Status)
	}
}

func TestPacklistService_Create_EmptyName(t *testing.T) {
	svc := newTestPacklistService(&mockPacklistRepo{}, &mockProjectRepo{})
	_, err := svc.Create(testCtx, testTenantID, uuid.New(), CreatePacklistRequest{ProjectID: uuid.New()})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestPacklistService_Create_ProjectNotFound(t *testing.T) {
	pr := &mockProjectRepo{
		getByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.Project, error) {
			return nil, domain.ErrProjectNotFound
		},
	}
	svc := newTestPacklistService(&mockPacklistRepo{}, pr)

	_, err := svc.Create(testCtx, testTenantID, uuid.New(), CreatePacklistRequest{
		ProjectID: uuid.New(),
		Name:      "Test",
	})
	if err == nil {
		t.Fatal("expected error when project not found")
	}
}

func TestPacklistService_AddItem_DefaultQuantity(t *testing.T) {
	svc := newTestPacklistService(&mockPacklistRepo{}, &mockProjectRepo{})

	item, err := svc.AddItem(testCtx, testTenantID, uuid.New(), AddPacklistItemRequest{
		EquipmentID:     uuid.New(),
		QuantityPlanned: 0,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if item.QuantityPlanned != 1 {
		t.Errorf("expected default quantity 1, got %d", item.QuantityPlanned)
	}
}

func TestPacklistService_UpdateItemStatus_InvalidStatus(t *testing.T) {
	svc := newTestPacklistService(&mockPacklistRepo{}, &mockProjectRepo{})

	err := svc.UpdateItemStatus(testCtx, testTenantID, uuid.New(), UpdateItemStatusRequest{Status: "invalid"})
	if !errors.Is(err, domain.ErrInvalidPacklistItemStatus) {
		t.Fatalf("expected ErrInvalidPacklistItemStatus, got %v", err)
	}
}

func TestPacklistService_UpdateItemStatus_InvalidTransition(t *testing.T) {
	plRepo := &mockPacklistRepo{
		getItemByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.PacklistItem, error) {
			return &domain.PacklistItem{Status: domain.PacklistItemStatusPlanned}, nil
		},
	}
	svc := newTestPacklistService(plRepo, &mockProjectRepo{})

	// planned -> loaded is not a valid direct transition
	err := svc.UpdateItemStatus(testCtx, testTenantID, uuid.New(), UpdateItemStatusRequest{Status: domain.PacklistItemStatusLoaded})
	if !errors.Is(err, domain.ErrInvalidItemStatusTransition) {
		t.Fatalf("expected ErrInvalidItemStatusTransition, got %v", err)
	}
}

func TestPacklistService_UpdateItemStatus_DamagedFromAny(t *testing.T) {
	plRepo := &mockPacklistRepo{
		getItemByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.PacklistItem, error) {
			return &domain.PacklistItem{Status: domain.PacklistItemStatusOnSite}, nil
		},
	}
	svc := newTestPacklistService(plRepo, &mockProjectRepo{})

	err := svc.UpdateItemStatus(testCtx, testTenantID, uuid.New(), UpdateItemStatusRequest{Status: domain.PacklistItemStatusDamaged})
	if err != nil {
		t.Fatalf("expected no error for damaged transition, got %v", err)
	}
}

func TestPacklistService_BulkUpdateItemStatus_EmptyIDs(t *testing.T) {
	svc := newTestPacklistService(&mockPacklistRepo{}, &mockProjectRepo{})

	_, err := svc.BulkUpdateItemStatus(testCtx, testTenantID, uuid.New(), BulkUpdateItemStatusRequest{
		ItemIDs: nil,
		Status:  domain.PacklistItemStatusPacked,
	})
	if err == nil {
		t.Fatal("expected error for empty item_ids")
	}
}

func TestPacklistService_BulkUpdateItemStatus_InvalidStatus(t *testing.T) {
	svc := newTestPacklistService(&mockPacklistRepo{}, &mockProjectRepo{})

	_, err := svc.BulkUpdateItemStatus(testCtx, testTenantID, uuid.New(), BulkUpdateItemStatusRequest{
		ItemIDs: []uuid.UUID{uuid.New()},
		Status:  "nonsense",
	})
	if !errors.Is(err, domain.ErrInvalidPacklistItemStatus) {
		t.Fatalf("expected ErrInvalidPacklistItemStatus, got %v", err)
	}
}
