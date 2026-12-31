package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sync"
	"testing"
)

func TestCountConcurrentCompletionCannotApplyTwoBaselines(t *testing.T) {
	f := rentalTest(t, 3)
	second := addCountEquipment(t, f, 2)
	first := f.createCount(t, []uuid.UUID{f.equipment, second}, nil)
	other := f.createCount(t, []uuid.UUID{second, f.equipment}, nil)
	for _, id := range []uuid.UUID{first.CountID, other.CountID} {
		f.measureCount(t, id, f.equipment, nil, 2, 0)
		f.measureCount(t, id, second, nil, 1, 0)
	}
	commands := []rental.CountCommand{f.countCommand(t, first.CountID, "complete"), f.countCommand(t, other.CountID, "complete")}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, id := range []uuid.UUID{first.CountID, other.CountID} {
		wg.Add(1)
		go func(id uuid.UUID, c rental.CountCommand) {
			defer wg.Done()
			_, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, c, allowLocation)
			errs <- err
		}(id, commands[i])
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else {
			requireConflict(t, err)
		}
	}
	if success != 1 || f.stock(t).QuantityAvailable != 2 {
		t.Fatal("concurrent counts applied the same baseline twice")
	}
	var count int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM rental_outbox WHERE event_type='stock.count_completed'`).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate completion outbox")
	}
}

func TestCountPlanningCanChangeWithoutInvalidatingPhysicalBaseline(t *testing.T) {
	f := rentalTest(t, 5)
	allocation := f.must(t, f.command(rental.Allocate, 5)).Allocation
	created := f.createCount(t, nil, nil)
	baseline := f.countDetail(t, created.CountID).Equipment[0].Baseline
	if baseline.PreparedRemaining != 0 {
		t.Fatal("test baseline already prepared")
	}
	bind := f.packing(allocation.ID)
	f.mustPacking(t, bind)
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 5))
	// Equipment added later is not silently included in an already frozen scope.
	newEquipment := addCountEquipment(t, f, 7)
	detail := f.countDetail(t, created.CountID)
	if detail.Check.EquipmentCount != 1 || len(detail.Equipment) != 1 || detail.Equipment[0].CurrentStockRevision != baseline.StockRevision {
		t.Fatal("scope or physical revision changed with planning")
	}
	f.measureCount(t, created.CountID, f.equipment, nil, 3, 0)
	result := f.mustCount(t, created.CountID, f.countCommand(t, created.CountID, "complete"))
	if len(result.Changes) != 1 || result.Changes[0].Before.PreparedRemaining != 5 || len(result.Changes[0].After.Conflicts) == 0 || result.Changes[0].After.PreparedRemaining != 5 {
		t.Fatal("live planning conflicts were ignored or rewritten")
	}
	untouched, err := f.repo.Stock(context.Background(), f.tenant, newEquipment)
	if err != nil || untouched.QuantityAvailable != 7 || untouched.StockRevision != 0 {
		t.Fatal("new equipment outside scope was changed")
	}
}
