package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"strings"
	"sync"
	"testing"
)

func countNumber(n int64) *int64 { return &n }
func (f *rentalFixture) createCount(t *testing.T, ids []uuid.UUID, locations ...*uuid.UUID) *rental.CountResult {
	t.Helper()
	result, err := f.repo.CreateCount(context.Background(), f.tenant, f.actor, rental.CountCreate{OperationID: uuid.New(), EquipmentIDs: ids, LocationIDs: locations, Notes: "Physical count"}, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func (f *rentalFixture) countDetail(t *testing.T, id uuid.UUID) *rental.CountDetail {
	t.Helper()
	d, err := f.repo.CountDetail(context.Background(), f.tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func (f *rentalFixture) countCommand(t *testing.T, id uuid.UUID, action string) rental.CountCommand {
	t.Helper()
	d := f.countDetail(t, id)
	return rental.CountCommand{OperationID: uuid.New(), Action: action, ExpectedRevision: &d.Check.Revision, Reason: "Physical evidence reviewed"}
}
func (f *rentalFixture) mustCount(t *testing.T, id uuid.UUID, c rental.CountCommand) *rental.CountResult {
	t.Helper()
	r, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, c, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func (f *rentalFixture) measureCount(t *testing.T, id, equipment uuid.UUID, location *uuid.UUID, available, blocked int64) *rental.CountResult {
	t.Helper()
	c := f.countCommand(t, id, "measure")
	c.EquipmentID = &equipment
	c.LocationID = location
	c.MeasuredAvailable = &available
	c.MeasuredBlocked = &blocked
	return f.mustCount(t, id, c)
}
func addCountEquipment(t *testing.T, f *rentalFixture, total int) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := f.pool.Exec(context.Background(), `INSERT INTO equipment(id,tenant_id,name,barcode,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'Count fixture','COUNT-EXTRA','available','operational',$3,$3,true)`, id, f.tenant, total)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
func TestCountAtomicLocatedCorrectionPreservesCustodyAndPlanning(t *testing.T) {
	f := rentalTest(t, 10)
	location := uuid.New()
	second := addCountEquipment(t, f, 4)
	f.mustMove(t, f.moveCommand(t, nil, &location, "available", 6))
	allocation := f.must(t, f.command(rental.Allocate, 8)).Allocation
	bind := f.packing(allocation.ID)
	f.mustPacking(t, bind)
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 8))
	out := f.command(rental.Checkout, 2)
	out.SourceUnassigned = true
	f.must(t, out)
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET status='in_maintenance',is_active=false WHERE id=$1`, second); err != nil {
		t.Fatal(err)
	}
	created := f.createCount(t, nil, nil, &location)
	id := created.CountID
	detail := f.countDetail(t, id)
	if detail.Check.ScopeMode != "all" || detail.Check.TenantID != f.tenant || len(detail.Lines) != 4 || len(detail.Equipment) != 2 || detail.Check.MeasuredLineCount != 0 {
		t.Fatal("scope not frozen")
	}
	for _, line := range detail.Lines {
		if line.MeasuredAvailable != nil || line.MeasuredBlocked != nil {
			t.Fatal("uncounted inferred as zero")
		}
	}
	complete := f.countCommand(t, id, "complete")
	_, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, complete, allowLocation)
	requireConflict(t, err)
	f.measureCount(t, id, f.equipment, nil, 2, 0)
	f.measureCount(t, id, f.equipment, &location, 2, 1)
	f.measureCount(t, id, second, nil, 4, 0)
	f.measureCount(t, id, second, &location, 0, 0)
	allocationsBefore, _ := f.repo.List(context.Background(), f.tenant, f.project, true)
	accepted := f.mustCount(t, id, f.countCommand(t, id, "complete"))
	if accepted.Check.Status != "completed" || len(accepted.Changes) != 2 || len(accepted.Lines) != 4 || accepted.Check.CompletedBy == nil || *accepted.Check.CompletedBy != f.actor {
		t.Fatal("incomplete receipt")
	}
	for _, change := range accepted.Changes {
		if change.After.StockRevision != change.Before.StockRevision+1 {
			t.Fatal("revision did not advance exactly once")
		}
		assertConserved(t, &change.After)
		if change.EquipmentID == f.equipment && (change.After.QuantityTotal != 7 || change.After.QuantityAvailable != 4 || change.After.QuantityBlocked != 1 || change.After.QuantityOutstanding != 2 || change.After.PreparedRemaining != 6 || len(change.After.Conflicts) == 0) {
			t.Fatalf("custody or shortage lost %+v", change.After)
		}
		if change.EquipmentID == second && (change.After.IsActive || change.After.Status != "in_maintenance") {
			t.Fatal("count cleared service hold")
		}
	}
	allocationsAfter, _ := f.repo.List(context.Background(), f.tenant, f.project, true)
	before, _ := json.Marshal(allocationsBefore)
	after, _ := json.Marshal(allocationsAfter)
	if string(before) != string(after) {
		t.Fatal("count rewrote allocation history")
	}
	var histories, outbox int
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM equipment_history WHERE action='stock.count_completed'),(SELECT count(*) FROM rental_outbox WHERE operation_id=$1)`, accepted.OperationID).Scan(&histories, &outbox); err != nil || histories != 2 || outbox != 1 {
		t.Fatalf("audit/outbox %d %d %v", histories, outbox, err)
	}
	if f.countDetail(t, id).Completion.OperationID != accepted.OperationID {
		t.Fatal("completed receipt not readable")
	}
}

func TestCountStaleStockExplicitRecountReplayAndTenant(t *testing.T) {
	f := rentalTest(t, 3)
	location := uuid.New()
	create := rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil, &location}, EquipmentIDs: []uuid.UUID{f.equipment}}
	original, err := f.repo.CreateCount(context.Background(), f.tenant, f.actor, create, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	id := original.CountID
	f.measureCount(t, id, f.equipment, nil, 3, 0)
	f.measureCount(t, id, f.equipment, &location, 0, 0)
	f.mustMove(t, f.moveCommand(t, nil, &location, "available", 1))
	stale := f.countDetail(t, id)
	if stale.Equipment[0].CurrentStockRevision == stale.Equipment[0].Baseline.StockRevision {
		t.Fatal("changed stock hidden from detail")
	}
	_, err = f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, f.countCommand(t, id, "complete"), allowLocation)
	requireConflict(t, err)
	recount := f.countCommand(t, id, "recount_equipment")
	recount.EquipmentID = &f.equipment
	reset := f.mustCount(t, id, recount)
	if reset.Check.MeasuredLineCount != 0 || len(reset.Lines) != 2 || reset.Lines[0].MeasuredAvailable != nil {
		t.Fatal("recount reused old evidence")
	}
	var evidence int
	if err := f.pool.QueryRow(context.Background(), `SELECT jsonb_array_length(payload->'before_lines') FROM stock_count_audit WHERE operation_id=$1`, recount.OperationID).Scan(&evidence); err != nil || evidence != 2 {
		t.Fatal("recount erased old evidence")
	}
	f.measureCount(t, id, f.equipment, nil, 2, 0)
	f.measureCount(t, id, f.equipment, &location, 1, 0)
	complete := f.countCommand(t, id, "complete")
	accepted := f.mustCount(t, id, complete)
	// A later movement and unavailable references cannot change a frozen receipt.
	f.mustMove(t, f.moveCommand(t, &location, nil, "available", 1))
	denied := func(context.Context, string, uuid.UUID) error {
		t.Error("replay did external verification")
		return apperrors.ErrInternal
	}
	replay, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, complete, denied)
	if err != nil {
		t.Fatal(err)
	}
	one, _ := json.Marshal(accepted)
	two, _ := json.Marshal(replay)
	if string(one) != string(two) {
		t.Fatal("completion receipt changed on replay")
	}
	history, err := f.repo.StockHistory(context.Background(), f.tenant, f.equipment)
	if err != nil || len(history) != 1 || history[0].Result.Action != "count_completed" || history[0].Result.OperationID != complete.OperationID {
		t.Fatalf("count stock history missing or duplicated: %+v %v", history, err)
	}
	replay, err = f.repo.CreateCount(context.Background(), f.tenant, f.actor, create, denied)
	if err != nil || replay.Check.Revision != 1 {
		t.Fatal("create replay did not recover frozen receipt")
	}
	_, err = f.repo.ExecuteCount(context.Background(), f.tenant, uuid.New(), id, complete, allowLocation)
	requireConflict(t, err)
	changed := complete
	changed.Reason = "different"
	_, err = f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, changed, allowLocation)
	requireConflict(t, err)
	_, err = f.repo.CountDetail(context.Background(), uuid.New(), id)
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("foreign count exposed")
	}
	list, total, err := f.repo.ListCounts(context.Background(), f.tenant, 1, 1)
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatal("count pagination failed")
	}
}

func TestCountCASIncludeEquipmentAndRollback(t *testing.T) {
	f := rentalTest(t, 2)
	second := addCountEquipment(t, f, 1)
	created := f.createCount(t, []uuid.UUID{f.equipment}, nil)
	id := created.CountID
	c := f.countCommand(t, id, "measure")
	c.EquipmentID = &f.equipment
	c.MeasuredAvailable = countNumber(2)
	c.MeasuredBlocked = countNumber(0)
	other := c
	other.OperationID = uuid.New()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, command := range []rental.CountCommand{c, other} {
		wg.Add(1)
		go func(command rental.CountCommand) {
			defer wg.Done()
			_, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, command, allowLocation)
			errs <- err
		}(command)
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
	if success != 1 {
		t.Fatal("count CAS allowed conflicting measurements")
	}
	include := f.countCommand(t, id, "include_equipment")
	include.EquipmentID = &second
	included := f.mustCount(t, id, include)
	if included.Check.EquipmentCount != 2 || included.Check.LineCount != 2 || included.Check.MeasuredLineCount != 1 {
		t.Fatal("discovered equipment did not extend scope")
	}
	f.measureCount(t, id, second, nil, 0, 0)
	complete := f.countCommand(t, id, "complete")
	before, _ := json.Marshal(f.stock(t))
	detailBefore, _ := json.Marshal(f.countDetail(t, id))
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox ADD CONSTRAINT reject_count CHECK(event_type<>'stock.count_completed') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, complete, allowLocation); err == nil {
		t.Fatal("failed outbox acknowledged")
	}
	after, _ := json.Marshal(f.stock(t))
	detailAfter, _ := json.Marshal(f.countDetail(t, id))
	if string(before) != string(after) || string(detailBefore) != string(detailAfter) {
		t.Fatal("partial completion escaped rollback")
	}
	var count int
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT COUNT(*) FROM rental_operations WHERE operation_id=$1)+(SELECT COUNT(*) FROM stock_count_audit WHERE operation_id=$1)+(SELECT COUNT(*) FROM equipment_history WHERE action='stock.count_completed')`, complete.OperationID).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed receipt/audit/history persisted")
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox DROP CONSTRAINT reject_count`); err != nil {
		t.Fatal(err)
	}
	accepted := f.mustCount(t, id, complete)
	if len(accepted.Changes) != 2 {
		t.Fatal("batch incomplete")
	}
	for _, change := range accepted.Changes {
		if change.EquipmentID == second && change.After.QuantityTotal != 0 {
			t.Fatal("explicit zero not applied")
		}
	}
}

func TestCountInactiveLocationAndScopeValidation(t *testing.T) {
	f := rentalTest(t, 4)
	location := uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &location, "available", 4))
	created := f.createCount(t, []uuid.UUID{f.equipment}, &location)
	id := created.CountID
	f.measureCount(t, id, f.equipment, &location, 5, 0)
	inactive := func(_ context.Context, kind string, _ uuid.UUID) error {
		if kind == "location" {
			return conflict("inactive destination")
		}
		return nil
	}
	complete := f.countCommand(t, id, "complete")
	_, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, complete, inactive)
	requireConflict(t, err)
	f.measureCount(t, id, f.equipment, &location, 3, 0)
	if _, err := f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, id, f.countCommand(t, id, "complete"), inactive); err != nil {
		t.Fatal("cannot count decrease at inactive location", err)
	}
	foreign := rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{&location}}
	_, err = f.repo.CreateCount(context.Background(), f.tenant, f.actor, foreign, func(context.Context, string, uuid.UUID) error { return apperrors.ErrNotFound })
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("foreign location accepted")
	}
	created = f.createCount(t, []uuid.UUID{f.equipment}, nil)
	cancel := f.countCommand(t, created.CountID, "cancel")
	cancelled := f.mustCount(t, created.CountID, cancel)
	if cancelled.Check.Status != "cancelled" {
		t.Fatal("cancel failed")
	}
	_, err = f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, created.CountID, f.countCommand(t, created.CountID, "complete"), allowLocation)
	requireConflict(t, err)
	// All-equipment scopes must fail explicitly instead of truncating membership.
	if _, err = f.pool.Exec(context.Background(), `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) SELECT gen_random_uuid(),$1,'Bulk fixture','available','operational',0,0,true FROM generate_series(1,500)`, f.tenant); err != nil {
		t.Fatal(err)
	}
	_, err = f.repo.CreateCount(context.Background(), f.tenant, f.actor, rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil}}, allowLocation)
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal("all-equipment scope silently truncated", err)
	}
}
