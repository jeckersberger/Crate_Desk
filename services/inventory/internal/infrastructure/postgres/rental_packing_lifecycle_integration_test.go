package postgres

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func (f *rentalFixture) packingLifecycle(packlist uuid.UUID, action string) rental.PackingLifecycleCommand {
	return rental.PackingLifecycleCommand{OperationID: uuid.New(), ProjectID: f.project, PacklistID: packlist, Action: action}
}
func (f *rentalFixture) executePackingLifecycle(c rental.PackingLifecycleCommand) (*rental.PackingLifecycleResult, error) {
	return f.repo.ExecutePackingLifecycle(context.Background(), f.tenant, f.actor, c, func(context.Context, string, uuid.UUID) error { return nil }, func(context.Context, uuid.UUID, uuid.UUID, string, string) error { return nil })
}
func (f *rentalFixture) mustPackingLifecycle(t *testing.T, c rental.PackingLifecycleCommand) *rental.PackingLifecycleResult {
	t.Helper()
	r, err := f.executePackingLifecycle(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRentalPackingLifecycleBalancesReplayAndReopen(t *testing.T) {
	f := rentalTest(t, 2)
	a := f.must(t, f.command(rental.Allocate, 2)).Allocation
	bind := f.packing(a.ID)
	f.mustPacking(t, bind)
	close := f.packingLifecycle(bind.PacklistID, rental.ClosePacking)
	_, err := f.executePackingLifecycle(close)
	requireConflict(t, err)
	packed := packingNext(bind, rental.SetPacked, 2)
	f.mustPacking(t, packed)
	_, err = f.executePackingLifecycle(close)
	requireConflict(t, err)
	f.must(t, f.command(rental.Checkout, 2))
	_, err = f.executePackingLifecycle(close)
	requireConflict(t, err)
	back := f.command(rental.Checkin, 2)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	accepted := f.mustPackingLifecycle(t, close)
	replay, err := f.repo.ExecutePackingLifecycle(context.Background(), f.tenant, f.actor, close, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	left, _ := json.Marshal(accepted)
	right, _ := json.Marshal(replay)
	if string(left) != string(right) {
		t.Fatal("lifecycle replay changed result")
	}
	_, err = f.executePackingLifecycle(f.packingLifecycle(bind.PacklistID, rental.ClosePacking))
	requireConflict(t, err)
	_, err = f.executePacking(packingNext(packed, rental.SetPacked, 2))
	requireConflict(t, err)
	_, err = f.execute(f.command(rental.Allocate, 3))
	requireConflict(t, err)
	opened := f.packingLifecycle(bind.PacklistID, rental.OpenPacking)
	r := f.mustPackingLifecycle(t, opened)
	if r.Version != accepted.Version+1 {
		t.Fatal("gate version did not advance")
	}
	_, err = f.executePackingLifecycle(close)
	requireConflict(t, err)
	f.mustPacking(t, packingNext(packed, rental.SetPacked, 2))
	f.mustPackingLifecycle(t, f.packingLifecycle(bind.PacklistID, rental.ClosePacking))
	_, err = f.executePackingLifecycle(opened)
	requireConflict(t, err)
}

func TestRentalPackingLifecycleClosedGateBlocksReconfirmation(t *testing.T) {
	f := rentalTest(t, 3)
	source := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 2)
	r := f.mustRequirement(t, source)
	bind := f.packing(*r.Requirement.AllocationID)
	f.mustPacking(t, bind)
	source.OperationID = uuid.New()
	source.ExpectedRevision = 1
	source.Status = rental.RequirementCancelled
	f.mustRequirement(t, source)
	f.mustPackingLifecycle(t, f.packingLifecycle(bind.PacklistID, rental.ClosePacking))
	source.OperationID = uuid.New()
	source.ExpectedRevision = 2
	source.Status = rental.RequirementConfirmed
	_, err := f.executeRequirement(source)
	requireConflict(t, err)
	_, err = f.executePacking(packingNext(bind, rental.UnbindPacking, 0))
	requireConflict(t, err)
	f.mustPackingLifecycle(t, f.packingLifecycle(bind.PacklistID, rental.OpenPacking))
	f.mustRequirement(t, source)
}

func TestRentalPackingLifecycleCloseWinsAgainstBind(t *testing.T) {
	f := rentalTest(t, 1)
	a := f.must(t, f.command(rental.Allocate, 1)).Allocation
	bind := f.packing(a.ID)
	entered, finish := make(chan struct{}), make(chan struct{})
	closed, bound := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := f.repo.ExecutePackingLifecycle(context.Background(), f.tenant, f.actor, f.packingLifecycle(bind.PacklistID, rental.ClosePacking), func(context.Context, string, uuid.UUID) error { return nil }, func(context.Context, uuid.UUID, uuid.UUID, string, string) error {
			close(entered)
			<-finish
			return nil
		})
		closed <- err
	}()
	<-entered
	go func() { _, err := f.executePacking(bind); bound <- err }()
	close(finish)
	if err := waitRentalError(t, closed); err != nil {
		t.Fatal(err)
	}
	requireConflict(t, waitRentalError(t, bound))
}

func TestRentalPackingLifecycleBindWinsAgainstClose(t *testing.T) {
	f := rentalTest(t, 1)
	a := f.must(t, f.command(rental.Allocate, 1)).Allocation
	bind := f.packing(a.ID)
	entered, finish := make(chan struct{}), make(chan struct{})
	bound, closed := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := f.repo.ExecutePacking(context.Background(), f.tenant, f.actor, bind, func(context.Context, string, uuid.UUID) error { return nil }, func(context.Context, uuid.UUID, uuid.UUID) error { close(entered); <-finish; return nil })
		bound <- err
	}()
	<-entered
	go func() {
		_, err := f.executePackingLifecycle(f.packingLifecycle(bind.PacklistID, rental.ClosePacking))
		closed <- err
	}()
	close(finish)
	if err := waitRentalError(t, bound); err != nil {
		t.Fatal(err)
	}
	requireConflict(t, waitRentalError(t, closed))
}

func TestRentalPackingLifecycleCloseWinsAgainstPreparationAndAllocation(t *testing.T) {
	for _, mutation := range []string{"prepare", "allocate"} {
		t.Run(mutation, func(t *testing.T) {
			f := rentalTest(t, 2)
			a := f.must(t, f.command(rental.Allocate, 1)).Allocation
			bind := f.packing(a.ID)
			f.mustPacking(t, bind)
			f.mustPacking(t, packingNext(bind, rental.SetPacked, 1))
			f.must(t, f.command(rental.Checkout, 1))
			back := f.command(rental.Checkin, 1)
			back.Disposition = rental.Serviceable
			f.must(t, back)
			entered, finish := make(chan struct{}), make(chan struct{})
			closed, mutated := make(chan error, 1), make(chan error, 1)
			go func() {
				_, err := f.repo.ExecutePackingLifecycle(context.Background(), f.tenant, f.actor, f.packingLifecycle(bind.PacklistID, rental.ClosePacking), func(context.Context, string, uuid.UUID) error { return nil }, func(context.Context, uuid.UUID, uuid.UUID, string, string) error {
					close(entered)
					<-finish
					return nil
				})
				closed <- err
			}()
			<-entered
			go func() {
				var err error
				if mutation == "prepare" {
					c := packingNext(bind, rental.SetPacked, 1)
					c.ExpectedRevision = 2
					_, err = f.executePacking(c)
				} else {
					_, err = f.execute(f.command(rental.Allocate, 2))
				}
				mutated <- err
			}()
			close(finish)
			if err := waitRentalError(t, closed); err != nil {
				t.Fatal(err)
			}
			requireConflict(t, waitRentalError(t, mutated))
		})
	}
}

func TestRentalPackingLifecycleAtomicRollbackAndIdentity(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	c := f.packingLifecycle(uuid.New(), rental.ClosePacking)
	if _, err := f.pool.Exec(ctx, `ALTER TABLE rental_outbox ADD CONSTRAINT fail_close_packing CHECK(event_type<>'rental.close_packing')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.executePackingLifecycle(c); err == nil {
		t.Fatal("expected outbox failure")
	}
	var count int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM rental_packing_gates`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("gate escaped rollback: %d %v", count, err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM rental_operations WHERE operation_id=$1`, c.OperationID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("operation escaped rollback: %d %v", count, err)
	}
	if _, err := f.pool.Exec(ctx, `ALTER TABLE rental_outbox DROP CONSTRAINT fail_close_packing`); err != nil {
		t.Fatal(err)
	}
	f.mustPackingLifecycle(t, c)
	changed := c
	changed.Action = rental.OpenPacking
	_, err := f.executePackingLifecycle(changed)
	requireConflict(t, err)
	changed.OperationID = uuid.New()
	changed.ProjectID = uuid.New()
	_, err = f.executePackingLifecycle(changed)
	requireConflict(t, err)
}
