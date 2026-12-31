package postgres

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"testing"
	"time"
)

func TestPostgresReservationJournalSurvivesRollbackAndPreservesHistory(t *testing.T) {
	project, p := testProjectDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Exhaust the primary pool with the single project transaction: independent
	// journal preparation must still commit without consuming a second slot.
	primaryConfig := project.pool.Config()
	primaryConfig.MaxConns = 1
	primary, err := pgxpool.NewWithConfig(ctx, primaryConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	project = NewProjectRepo(primary)
	journalConfig := primary.Config()
	journalConfig.MaxConns = 1
	journalPool, err := pgxpool.NewWithConfig(ctx, journalConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer journalPool.Close()
	repo := NewReservationRepo(primary, journalPool)
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	legacy := domain.Reservation{ID: uuid.New(), TenantID: p.TenantID, ProjectID: p.ID, EquipmentID: uuid.New(), Quantity: 2, StartDate: start, EndDate: start, Status: "pending"}
	if err := repo.Create(ctx, &legacy); err != nil {
		t.Fatal(err)
	}
	op := domain.ReservationOperation{RequestHash: "status:id:confirmed", Original: legacy, Command: rental.RequirementCommand{OperationID: uuid.New(), RequirementID: legacy.ID, ProjectID: p.ID, EquipmentID: legacy.EquipmentID, Kind: "reservation", Quantity: 2, StartsAt: start, EndsAt: start.AddDate(0, 0, 1), Status: "confirmed", ExpectedRevision: 0}}
	allocation := uuid.New()
	result := &rental.RequirementResult{OperationID: op.Command.OperationID, AcceptedAt: time.Now(), Requirement: rental.Requirement{ID: legacy.ID, ProjectID: p.ID, EquipmentID: legacy.EquipmentID, Kind: "reservation", Quantity: 2, StartsAt: start, EndsAt: start.AddDate(0, 0, 1), Status: "confirmed", Revision: 1, AllocationID: &allocation}}
	projection := legacy
	projection.Status = "confirmed"
	projection.RentalRequirementID = &legacy.ID
	projection.RentalRevision = 1
	projection.AllocationID = &allocation
	failure := errors.New("local commit failure after core acceptance")
	err = project.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
		if _, err := repo.PrepareOperation(txctx, p.TenantID, &op); err != nil {
			return err
		}
		if err := repo.SaveProjection(txctx, &projection, result); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("unexpected transaction result: %v", err)
	}
	stored, err := repo.FindOperation(ctx, p.TenantID, op.Command.OperationID)
	if err != nil || stored == nil || stored.Command != op.Command || stored.Original.Status != "pending" || stored.Original.RentalRequirementID != nil {
		t.Fatalf("immutable preparation lost: %+v %v", stored, err)
	}
	unchanged, err := repo.GetByID(ctx, legacy.ID, p.TenantID)
	if err != nil || unchanged.Status != "pending" || unchanged.RentalRequirementID != nil {
		t.Fatalf("projection did not roll back: %+v %v", unchanged, err)
	}
	if other, err := repo.FindOperation(ctx, uuid.New(), op.Command.OperationID); err != nil || other != nil {
		t.Fatal("cross-tenant journal exposed")
	}
	different := op
	different.RequestHash = "cancel:id"
	if _, err := repo.PrepareOperation(ctx, p.TenantID, &different); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("key conflict not rejected: %v", err)
	}
	// Retry preparation cannot replace the previously frozen core revision.
	err = project.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
		retry := op
		retry.Command.ExpectedRevision = 99
		frozen, err := repo.PrepareOperation(txctx, p.TenantID, &retry)
		if err != nil {
			return err
		}
		if frozen.Command.ExpectedRevision != 0 {
			return errors.New("retry recalculated revision")
		}
		return repo.SaveProjection(txctx, &projection, result)
	})
	if err != nil {
		t.Fatal(err)
	}
	linked, err := repo.GetByID(ctx, legacy.ID, p.TenantID)
	if err != nil || linked.RentalRevision != 1 || linked.RentalRequirementID == nil || linked.AllocationID == nil {
		t.Fatalf("projection retry not linked: %+v %v", linked, err)
	}
	err = project.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
		if err := project.RequireLegacyMaterialReconciled(txctx, p.ID, p.TenantID); err != nil {
			return err
		}
		return project.RequireReservationHistoryPreserved(txctx, p.ID, p.TenantID)
	})
	if !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("mapped history was deletable: %v", err)
	}
	// A stale projection cannot replace a later accepted revision, independently
	// of the core's own superseded-operation check.
	newer := projection
	newer.RentalRevision = 2
	newer.Status = "cancelled"
	newer.AllocationID = nil
	if err := project.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error { return repo.SaveProjection(txctx, &newer, result) }); err != nil {
		t.Fatal(err)
	}
	if err := project.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error { return repo.SaveProjection(txctx, &projection, result) }); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("old projection overwrote later state: %v", err)
	}
}

func TestPostgresReservationPreparedHistoryPreventsDeletion(t *testing.T) {
	project, p := testProjectDB(t)
	ctx := context.Background()
	repo := NewReservationRepo(project.pool)
	op := domain.ReservationOperation{RequestHash: "create", Command: rental.RequirementCommand{OperationID: uuid.New(), RequirementID: uuid.New(), ProjectID: p.ID}}
	if _, err := repo.PrepareOperation(ctx, p.TenantID, &op); err != nil {
		t.Fatal(err)
	}
	err := project.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
		if err := project.RequireReservationHistoryPreserved(txctx, p.ID, p.TenantID); err != nil {
			return err
		}
		return project.Delete(txctx, p.ID, p.TenantID)
	})
	if !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("prepared remote history could be erased: %v", err)
	}
	if _, err := project.GetByID(ctx, p.ID, p.TenantID); err != nil {
		t.Fatal("project deleted")
	}
}
