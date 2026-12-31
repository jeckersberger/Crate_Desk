package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"testing"
	"time"
)

func TestFlightcaseBarcodeResolutionCannotReturnChangedBarcode(t *testing.T) {
	f := rentalTest(t, 5)
	created := caseFixture(t, f)
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE flightcases SET barcode='NEW-CODE' WHERE id=$1`, created.Snapshot.Case.ID); err != nil {
		t.Fatal(err)
	}
	type reply struct {
		s   *rental.FlightcaseSnapshot
		err error
	}
	done := make(chan reply, 1)
	go func() { s, e := f.repo.ResolveFlightcaseBarcode(ctx, f.tenant, "CASE-TEST"); done <- reply{s, e} }()
	// The resolver must wait for the case writer, then re-evaluate its selector.
	deadline := time.Now().Add(3 * time.Second)
	blocked := false
	for time.Now().Before(deadline) {
		if err = f.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND query LIKE '%flightcases%' AND pid<>pg_backend_pid())`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("resolver did not lock the selected case")
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.err == nil {
		t.Fatalf("old barcode returned %+v", result.s)
	}
	resolved, err := f.repo.ResolveFlightcaseBarcode(ctx, f.tenant, " NEW-CODE ")
	if err != nil || resolved.Case.Barcode != "NEW-CODE" {
		t.Fatal(err, resolved)
	}
}
func TestFlightcaseExtraObservedZeroRemainsIncompleteAndLegacyRevision(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	created := caseFixture(t, f)
	extra := addCountEquipment(t, f, 2)
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET barcode='EXTRA' WHERE id=$1`, extra); err != nil {
		t.Fatal(err)
	}
	q, zero := int64(3), int64(0)
	c := checkCommand(created.Snapshot, &q)
	c.Measurements = append(c.Measurements, rental.FlightcaseMeasured{EquipmentID: extra, Quantity: &zero})
	c.Observations = append(c.Observations, rental.FlightcaseObservation{Kind: "barcode", Value: "EXTRA", EquipmentID: &extra})
	result, err := f.repo.CheckFlightcase(ctx, f.tenant, f.actor, created.Snapshot.Case.ID, c)
	if err != nil || result.Status != "incomplete" {
		t.Fatal(err, result)
	}
	if _, err = f.pool.Exec(ctx, `INSERT INTO flightcase_items(id,flightcase_id,equipment_id,quantity) VALUES($1,$2,$3,1)`, uuid.New(), created.Snapshot.Case.ID, extra); err != nil {
		t.Fatal(err)
	}
	current, err := f.repo.FlightcaseSnapshot(ctx, f.tenant, created.Snapshot.Case.ID)
	if err != nil || current.Case.Revision <= created.Snapshot.Case.Revision {
		t.Fatal(err, current)
	}
	c.OperationID = uuid.New()
	_, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, created.Snapshot.Case.ID, c)
	requireConflict(t, err)
}
func TestFlightcaseManagementReplayPaginationAndReplacementCAS(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	c := rental.FlightcaseCreate{OperationID: uuid.New(), Name: "Synthetic crate", Barcode: "EXACT", Items: []rental.FlightcaseExpected{{EquipmentID: f.equipment, Quantity: 1}}}
	first, err := f.repo.CreateFlightcase(ctx, f.tenant, f.actor, c)
	if err != nil {
		t.Fatal(err)
	}
	command := rental.FlightcaseCommand{OperationID: uuid.New(), Action: "replace", ExpectedRevision: first.Snapshot.Case.Revision, Name: "New crate", Barcode: "NEW", Items: []rental.FlightcaseExpected{{EquipmentID: f.equipment, Quantity: 2}}}
	changed, err := f.repo.ExecuteFlightcase(ctx, f.tenant, f.actor, first.Snapshot.Case.ID, command)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := f.repo.CreateFlightcase(ctx, f.tenant, f.actor, c)
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, first, retry)
	retry, err = f.repo.ExecuteFlightcase(ctx, f.tenant, f.actor, first.Snapshot.Case.ID, command)
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, changed, retry)
	command.OperationID = uuid.New()
	_, err = f.repo.ExecuteFlightcase(ctx, f.tenant, f.actor, first.Snapshot.Case.ID, command)
	requireConflict(t, err)
	list, total, err := f.repo.ListFlightcases(ctx, f.tenant, 1, 1, "New", "true")
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatal(err, total)
	}
	list, total, err = f.repo.ListFlightcases(ctx, uuid.New(), 1, 1, "", "all")
	if err != nil || total != 0 || len(list) != 0 {
		t.Fatal(err, total)
	}
}
