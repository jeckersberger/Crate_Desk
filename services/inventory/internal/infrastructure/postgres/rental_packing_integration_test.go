package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sync"
	"testing"
)

func (f *rentalFixture) packing(allocation uuid.UUID) rental.PackingCommand {
	return rental.PackingCommand{OperationID: uuid.New(), Action: rental.BindPacking, ItemID: uuid.New(), PacklistID: uuid.New(), ProjectID: f.project, AllocationID: allocation}
}
func (f *rentalFixture) executePacking(c rental.PackingCommand) (*rental.PackingResult, error) {
	return f.repo.ExecutePacking(context.Background(), f.tenant, f.actor, c, func(context.Context, string, uuid.UUID) error { return nil }, func(context.Context, uuid.UUID, uuid.UUID) error { return nil })
}
func (f *rentalFixture) mustPacking(t *testing.T, c rental.PackingCommand) *rental.PackingResult {
	t.Helper()
	r, err := f.executePacking(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func packingNext(c rental.PackingCommand, action string, qty int) rental.PackingCommand {
	c.OperationID = uuid.New()
	c.Action = action
	c.QuantityPacked = qty
	c.ExpectedRevision++
	return c
}

func TestRentalPackingPhysicalProjectionAndGuards(t *testing.T) {
	f := rentalTest(t, 5)
	a := f.must(t, f.command(rental.Allocate, 5)).Allocation
	bind := f.packing(a.ID)
	f.mustPacking(t, bind)
	_, err := f.execute(f.command(rental.Checkout, 1))
	requireConflict(t, err)
	pack := packingNext(bind, rental.SetPacked, 3)
	f.mustPacking(t, pack)
	tooMany := packingNext(pack, rental.SetPacked, 6)
	_, err = f.executePacking(tooMany)
	requireConflict(t, err)
	_, err = f.execute(f.command(rental.Allocate, 2))
	requireConflict(t, err)
	_, err = f.execute(f.command(rental.Release, 0))
	requireConflict(t, err)
	f.must(t, f.command(rental.Checkout, 2))
	unpack := packingNext(pack, rental.SetPacked, 1)
	_, err = f.executePacking(unpack)
	requireConflict(t, err)
	_, err = f.execute(f.command(rental.Checkout, 2))
	requireConflict(t, err)
	back := f.command(rental.Checkin, 1)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	rows, err := f.repo.ListPacking(context.Background(), f.tenant, &f.project, &bind.PacklistID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].QuantityPacked != 3 || rows[0].Allocation.CheckedOut != 2 || rows[0].Allocation.Returned != 1 || rows[0].Allocation.Outstanding != 1 {
		t.Fatalf("incorrect physical projection: %+v", rows)
	}
	unbind := packingNext(pack, rental.UnbindPacking, 0)
	_, err = f.executePacking(unbind)
	requireConflict(t, err)
	f.must(t, f.command(rental.Checkout, 1))
}

func TestRentalPackingConcurrentBindReplayAndSupersession(t *testing.T) {
	f := rentalTest(t, 2)
	a := f.must(t, f.command(rental.Allocate, 2)).Allocation
	commands := []rental.PackingCommand{f.packing(a.ID), f.packing(a.ID)}
	var wg sync.WaitGroup
	type outcome struct {
		index  int
		result *rental.PackingResult
		err    error
	}
	results := make(chan outcome, 2)
	for i, c := range commands {
		wg.Add(1)
		go func(i int, c rental.PackingCommand) {
			defer wg.Done()
			r, e := f.executePacking(c)
			results <- outcome{i, r, e}
		}(i, c)
	}
	wg.Wait()
	close(results)
	wins := 0
	var winner outcome
	for o := range results {
		if o.err == nil {
			wins++
			winner = o
		} else {
			requireConflict(t, o.err)
		}
	}
	if wins != 1 {
		t.Fatalf("accepted %d bindings", wins)
	}
	command := commands[winner.index]
	replay := f.mustPacking(t, command)
	left, _ := json.Marshal(winner.result)
	right, _ := json.Marshal(replay)
	if string(left) != string(right) {
		t.Fatal("replay changed acknowledgement")
	}
	changed := command
	changed.PacklistID = uuid.New()
	_, err := f.executePacking(changed)
	requireConflict(t, err)
	packed := packingNext(command, rental.SetPacked, 1)
	f.mustPacking(t, packed)
	_, err = f.executePacking(command)
	requireConflict(t, err)
	// A different actor can retry an unchanged operation within the tenant.
	r, err := f.repo.ExecutePacking(context.Background(), f.tenant, uuid.New(), packed, nil, nil)
	if err != nil || r.Packing.Revision != 2 {
		t.Fatalf("valid replay: %v", err)
	}
}

func TestRentalPackingRemovedSnapshotAndRebinding(t *testing.T) {
	f := rentalTest(t, 3)
	a := f.must(t, f.command(rental.Allocate, 3)).Allocation
	bind := f.packing(a.ID)
	f.mustPacking(t, bind)
	remove := packingNext(bind, rental.UnbindPacking, 0)
	f.mustPacking(t, remove)
	replacement := f.packing(a.ID)
	f.mustPacking(t, replacement)
	f.mustPacking(t, packingNext(replacement, rental.SetPacked, 2))
	f.must(t, f.command(rental.Checkout, 1))
	rows, err := f.repo.ListPacking(context.Background(), f.tenant, &f.project, &bind.PacklistID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("removed projection: %v %+v", err, rows)
	}
	if rows[0].Status != "removed" || rows[0].Allocation.CheckedOut != 0 || rows[0].QuantityPacked != 0 {
		t.Fatal("removed snapshot changed after rebinding")
	}
	f.mustPacking(t, remove)
}

func TestRentalPackingSourcesAndAggregateReadyDistribution(t *testing.T) {
	f := rentalTest(t, 5)
	source := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 3)
	requirement := f.mustRequirement(t, source)
	allocation := *requirement.Requirement.AllocationID
	f.must(t, f.command(rental.Allocate, 2))
	bind := f.packing(allocation)
	f.mustPacking(t, bind)
	packed := packingNext(bind, rental.SetPacked, 1)
	f.mustPacking(t, packed)
	reduced := source
	reduced.OperationID = uuid.New()
	reduced.ExpectedRevision = 1
	reduced.Quantity = 1
	f.mustRequirement(t, reduced)
	// Binding and preparing did not reserve again or consume physical stock.
	var total, available, count int
	if err := f.pool.QueryRow(context.Background(), `SELECT quantity_total,quantity_available FROM equipment WHERE id=$1`, f.equipment).Scan(&total, &available); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM rental_allocations WHERE tenant_id=$1`, f.tenant).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if total != 5 || available != 5 || count != 2 {
		t.Fatalf("packing changed stock or allocations: %d %d %d", total, available, count)
	}
	cancel := reduced
	cancel.OperationID = uuid.New()
	cancel.ExpectedRevision = 2
	cancel.Status = rental.RequirementCancelled
	_, err := f.executeRequirement(cancel)
	requireConflict(t, err)
	move := f.command(rental.Checkout, 3)
	result := f.must(t, move)
	if result.Allocation.CheckedOut != 3 {
		t.Fatal("aggregate did not use ready and unbound balances")
	}
	back := f.command(rental.Checkin, 2)
	back.Disposition = rental.Serviceable
	f.must(t, back)
}

func TestRentalPackingBindDerivesExistingCheckout(t *testing.T) {
	f := rentalTest(t, 3)
	a := f.must(t, f.command(rental.Allocate, 3)).Allocation
	f.must(t, f.command(rental.Checkout, 2))
	r := f.mustPacking(t, f.packing(a.ID))
	if r.Packing.QuantityPacked != 2 || r.Packing.Allocation.CheckedOut != 2 {
		t.Fatal("bind lost proven checkout history")
	}
	_, err := f.execute(f.command(rental.Checkout, 1))
	requireConflict(t, err)
}

func TestRentalPackingAtomicRollbackAndParentFailure(t *testing.T) {
	f := rentalTest(t, 2)
	a := f.must(t, f.command(rental.Allocate, 2)).Allocation
	c := f.packing(a.ID)
	ctx := context.Background()
	_, err := f.repo.ExecutePacking(ctx, f.tenant, f.actor, c, func(context.Context, string, uuid.UUID) error { return nil }, func(context.Context, uuid.UUID, uuid.UUID) error { return apperrors.ErrNotFound })
	if err == nil {
		t.Fatal("accepted unverified parent")
	}
	foreign := c
	foreign.ProjectID = uuid.New()
	_, err = f.executePacking(foreign)
	if err == nil {
		t.Fatal("accepted foreign project allocation")
	}
	_, err = f.repo.ExecutePacking(ctx, uuid.New(), f.actor, c, func(context.Context, string, uuid.UUID) error { return nil }, func(context.Context, uuid.UUID, uuid.UUID) error { return nil })
	if err == nil {
		t.Fatal("accepted foreign tenant allocation")
	}
	if _, err = f.pool.Exec(ctx, `ALTER TABLE rental_outbox ADD CONSTRAINT fail_packing CHECK(event_type<>'rental.packing')`); err != nil {
		t.Fatal(err)
	}
	_, err = f.executePacking(c)
	if err == nil {
		t.Fatal("expected injected outbox failure")
	}
	for _, query := range []string{`SELECT count(*) FROM rental_packing_items`, `SELECT count(*) FROM rental_operations WHERE operation_id=$1`, `SELECT count(*) FROM equipment_history WHERE action='rental.packing'`} {
		var n int
		var args []any
		if query == `SELECT count(*) FROM rental_operations WHERE operation_id=$1` {
			args = []any{c.OperationID}
		}
		if err := f.pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("rollback left %d rows: %s", n, query)
		}
	}
	if _, err = f.pool.Exec(ctx, `ALTER TABLE rental_outbox DROP CONSTRAINT fail_packing`); err != nil {
		t.Fatal(err)
	}
	f.mustPacking(t, c)
}

func TestRentalPackingRequirementQuantityAndExplicitCheckout(t *testing.T) {
	f := rentalTest(t, 5)
	c := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 3)
	r := f.mustRequirement(t, c)
	bind := f.packing(*r.Requirement.AllocationID)
	f.mustPacking(t, bind)
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 2))
	c.OperationID = uuid.New()
	c.ExpectedRevision = 1
	c.Quantity = 1
	_, err := f.executeRequirement(c)
	requireConflict(t, err)
	c.Quantity = 3
	c.Status = rental.RequirementPending
	_, err = f.executeRequirement(c)
	requireConflict(t, err)
	f.must(t, f.command(rental.Allocate, 2))
	checkout := f.command(rental.Checkout, 3)
	checkout.AllocationID = r.Requirement.AllocationID
	_, err = f.execute(checkout)
	requireConflict(t, err)
	checkout.Quantity = 2
	result := f.must(t, checkout)
	if result.Allocation.ID != *r.Requirement.AllocationID || result.Allocation.CheckedOut != 2 {
		t.Fatal("selector escaped its prepared allocation")
	}
}

func TestRentalPackingClosedGateAndReleasedAllocation(t *testing.T) {
	f := rentalTest(t, 2)
	a := f.must(t, f.command(rental.Allocate, 2)).Allocation
	f.must(t, f.command(rental.Release, 0))
	_, err := f.executePacking(f.packing(a.ID))
	requireConflict(t, err)
	f.must(t, f.command(rental.Allocate, 2))
	if _, err := f.pool.Exec(context.Background(), `UPDATE rental_project_gates SET state='closed' WHERE tenant_id=$1 AND project_id=$2`, f.tenant, f.project); err != nil {
		t.Fatal(err)
	}
	_, err = f.executePacking(f.packing(a.ID))
	requireConflict(t, err)
}
