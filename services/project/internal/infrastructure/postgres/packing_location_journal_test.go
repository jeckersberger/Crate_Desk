package postgres

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"testing"
)

func TestPostgresPackingLocationSelectorsSurviveLocalRollback(t *testing.T) {
	project, repo, p, header := packingPGFixture(t)
	source := uuid.New()
	allocation := uuid.New()
	for _, unassigned := range []bool{false, true} {
		c := &rental.Command{OperationID: uuid.New(), Action: rental.Checkout, ProjectID: &p.ID, EquipmentID: uuid.New(), AllocationID: &allocation, Quantity: 1, SourceUnassigned: unassigned}
		if !unassigned {
			c.LocationID = &source
		}
		op := &domain.PackingOperation{OperationID: c.OperationID, ProjectID: p.ID, PacklistID: header.ID, ItemID: uuid.New(), Action: "movement", RequestHash: uuid.NewString(), Movement: c}
		failed := errors.New("local projection failure")
		err := project.WithProjectLock(context.Background(), p.ID, p.TenantID, func(ctx context.Context) error {
			if _, err := repo.PreparePackingOperation(ctx, p.TenantID, op); err != nil {
				return err
			}
			return failed
		})
		if !errors.Is(err, failed) {
			t.Fatal(err)
		}
		stored, err := repo.FindPackingOperation(context.Background(), p.TenantID, c.OperationID)
		if err != nil || stored == nil || stored.Movement == nil {
			t.Fatalf("durable movement lost %v", err)
		}
		if stored.Movement.SourceUnassigned != unassigned || (unassigned && stored.Movement.LocationID != nil) || (!unassigned && (stored.Movement.LocationID == nil || *stored.Movement.LocationID != source)) {
			t.Fatal("journal lost chosen source")
		}
		// Even a caller reusing the original hash cannot mutate a prepared command:
		// authority retries must use the original durable selector.
		changed := *c
		other := uuid.New()
		changed.LocationID = &other
		changed.SourceUnassigned = false
		candidate := *op
		candidate.Movement = &changed
		frozen, err := repo.PreparePackingOperation(context.Background(), p.TenantID, &candidate)
		if err != nil {
			t.Fatal(err)
		}
		if frozen.Movement.SourceUnassigned != unassigned || (!unassigned && *frozen.Movement.LocationID != source) || (unassigned && frozen.Movement.LocationID != nil) {
			t.Fatal("replay changed frozen source")
		}
	}
}
