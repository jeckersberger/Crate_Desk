package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type legacyStateRepo struct {
	domain.EquipmentRepository
	current    *domain.Equipment
	readErr    error
	writeErr   error
	writes     int
	t          *testing.T
	id, tenant uuid.UUID
}

func (r *legacyStateRepo) GetByID(_ context.Context, id, tenant uuid.UUID) (*domain.Equipment, error) {
	if id != r.id || tenant != r.tenant {
		r.t.Fatal("lookup lost equipment or tenant identity")
	}
	return r.current, r.readErr
}
func (r *legacyStateRepo) UpdateStatus(_ context.Context, id, tenant uuid.UUID, _ string) error {
	if id != r.id || tenant != r.tenant {
		r.t.Fatal("mutation lost equipment or tenant identity")
	}
	r.writes++
	return r.writeErr
}
func (r *legacyStateRepo) UpdateCondition(ctx context.Context, id, tenant uuid.UUID, value string) error {
	return r.UpdateStatus(ctx, id, tenant, value)
}

type neverLegacyHistory struct {
	domain.EquipmentHistoryRepository
	t *testing.T
}

func (h *neverLegacyHistory) Record(context.Context, *domain.EquipmentHistory) error {
	h.t.Fatal("legacy no-op or rejected change must never write history")
	return nil
}

func TestLegacyEquipmentStateDoesNotInventHistory(t *testing.T) {
	for _, field := range []string{"status", "condition"} {
		for _, scenario := range []string{"unchanged", "protected_change", "concurrent_noop", "missing"} {
			t.Run(field+"/"+scenario, func(t *testing.T) {
				id, tenant := uuid.New(), uuid.New()
				r := &legacyStateRepo{t: t, id: id, tenant: tenant, current: &domain.Equipment{Status: "available", Condition: "operational"}}
				target := "damaged"
				var want error
				wantWrites := 1
				switch scenario {
				case "unchanged":
					if field == "status" {
						target = r.current.Status
					} else {
						target = r.current.Condition
					}
					wantWrites = 0
				case "protected_change":
					r.writeErr = apperrors.ErrConflict
					want = apperrors.ErrConflict
				case "concurrent_noop":
					// A stock command reaches target after the read. The guard
					// accepts the now-current value without changing equipment.
				case "missing":
					r.current, r.readErr = nil, apperrors.ErrNotFound
					want, wantWrites = apperrors.ErrNotFound, 0
				}
				s := NewEquipmentService(r, &neverLegacyHistory{t: t}, noopLogger())
				var err error
				if field == "status" {
					err = s.UpdateStatus(context.Background(), id, tenant, uuid.New(), UpdateStatusRequest{Status: target})
				} else {
					err = s.UpdateCondition(context.Background(), id, tenant, uuid.New(), UpdateConditionRequest{Condition: target})
				}
				if !errors.Is(err, want) {
					t.Fatalf("error = %v, want %v", err, want)
				}
				if r.writes != wantWrites {
					t.Fatalf("repository writes = %d, want %d", r.writes, wantWrites)
				}
			})
		}
	}
}
