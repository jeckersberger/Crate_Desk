package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func caseFixture(t *testing.T, f *rentalFixture) *rental.FlightcaseManagementResult {
	t.Helper()
	c := rental.FlightcaseCreate{OperationID: uuid.New(), Name: "Synthetischer Prüfcase", Barcode: "CASE-TEST", Description: "Testdaten", Items: []rental.FlightcaseExpected{{EquipmentID: f.equipment, Quantity: 3}}}
	result, err := f.repo.CreateFlightcase(context.Background(), f.tenant, f.actor, c)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func checkCommand(s rental.FlightcaseSnapshot, q *int64) rental.FlightcaseCheck {
	return rental.FlightcaseCheck{OperationID: uuid.New(), ExpectedRevision: s.Case.Revision, SnapshotSHA256: s.SHA256, Measurements: []rental.FlightcaseMeasured{{EquipmentID: s.Items[0].EquipmentID, Quantity: q}}, Observations: []rental.FlightcaseObservation{}, Notes: "Synthetische Prüfung"}
}
func caseResolve(id *uuid.UUID, action string, c any) rental.FlightcaseResolve {
	raw, _ := json.Marshal(c)
	return rental.FlightcaseResolve{CaseID: id, Action: action, Command: raw}
}
func TestFlightcaseImmutableCheckQuantitiesReplayAndWire(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	created := caseFixture(t, f)
	id := created.Snapshot.Case.ID
	before := f.stock(t)
	q := int64(3)
	c := checkCommand(created.Snapshot, &q)
	report, err := f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "complete" || len(report.Lines) != 1 || report.Lines[0].ActualQuantity == nil {
		t.Fatal(report)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replay, e := f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
			if e != nil {
				t.Error(e)
				return
			}
			sameResolution(t, report, replay)
		}()
	}
	wg.Wait()
	resolution, err := f.repo.ResolveFlightcaseOperation(ctx, f.tenant, f.actor, c.OperationID, caseResolve(&id, "check", c))
	if err != nil || resolution.Outcome != "accepted" {
		t.Fatal(err, resolution)
	}
	empty := rental.FlightcaseCommand{OperationID: uuid.New(), Action: "replace", ExpectedRevision: created.Snapshot.Case.Revision, Name: "Changed", Items: []rental.FlightcaseExpected{}}
	changed, err := f.repo.ExecuteFlightcase(ctx, f.tenant, f.actor, id, empty)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, report, replay)
	stale := c
	stale.OperationID = uuid.New()
	_, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, stale)
	requireConflict(t, err)
	_, err = f.repo.CheckFlightcase(ctx, f.tenant, uuid.New(), id, c)
	requireConflict(t, err)
	got, err := f.repo.FlightcaseReport(ctx, f.tenant, id, report.ID)
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, report, got)
	list, total, err := f.repo.FlightcaseReports(ctx, f.tenant, id, 1, 20)
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatal(err, total)
	}
	emptyCheck := rental.FlightcaseCheck{OperationID: uuid.New(), ExpectedRevision: changed.Snapshot.Case.Revision, SnapshotSHA256: changed.Snapshot.SHA256, Measurements: []rental.FlightcaseMeasured{}, Observations: []rental.FlightcaseObservation{}}
	emptyReport, err := f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, emptyCheck)
	if err != nil || emptyReport.Status != "incomplete" {
		t.Fatal(err, emptyReport)
	}
	sameResolution(t, before, f.stock(t))
	if dir := os.Getenv("FLIGHTCASE_WIRE_DIR"); dir != "" {
		raw, e := json.MarshalIndent(map[string]any{"tenant_id": f.tenant, "actor_id": f.actor, "create_receipt": created, "snapshot": created.Snapshot, "check_command": c, "report": report, "resolution": resolution}, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		if e = os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "flightcase-wire.json"), raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestFlightcaseMeasurementsUnknownExtrasAndRFIDIdentity(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	tag := "AABB"
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET barcode='ITEM-1',rfid_tag=$2,rfid_revision=1 WHERE id=$1`, f.equipment, tag); err != nil {
		t.Fatal(err)
	}
	created := caseFixture(t, f)
	id := created.Snapshot.Case.ID
	rev := int64(1)
	q := int64(3)
	c := checkCommand(created.Snapshot, &q)
	for i := 0; i < 4; i++ {
		c.Observations = append(c.Observations, rental.FlightcaseObservation{Kind: "rfid", Value: tag, EquipmentID: &f.equipment, RFIDRevision: &rev})
	}
	report, err := f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	if err != nil || report.Status != "complete" || *report.Lines[0].ActualQuantity != 3 {
		t.Fatal(err, report)
	}
	c.OperationID = uuid.New()
	c.Measurements[0].Quantity = nil
	report, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	if err != nil || report.Status != "incomplete" || report.Lines[0].MissingQuantity != 0 {
		t.Fatal(err, report)
	}
	zero := int64(0)
	c.OperationID = uuid.New()
	c.Measurements[0].Quantity = &zero
	report, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	if err != nil || report.Lines[0].MissingQuantity != 3 {
		t.Fatal(err, report)
	}
	extra := addCountEquipment(t, f, 5)
	c.OperationID = uuid.New()
	c.Measurements[0].Quantity = &q
	c.Measurements = append(c.Measurements, rental.FlightcaseMeasured{EquipmentID: extra, Quantity: &q})
	c.Observations = append(c.Observations, rental.FlightcaseObservation{Kind: "barcode", Value: "UNKNOWN"})
	report, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	if err != nil || report.Status != "incomplete" || len(report.Lines) != 2 {
		t.Fatal(err, report)
	}
	if _, err = f.pool.Exec(ctx, `UPDATE equipment SET rfid_revision=2 WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	c.OperationID = uuid.New()
	_, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	requireConflict(t, err)
	snapshot, err := f.repo.FlightcaseSnapshot(ctx, f.tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	c.ExpectedRevision = snapshot.Case.Revision
	c.SnapshotSHA256 = snapshot.SHA256
	_, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
	requireConflict(t, err)
}
func TestFlightcaseTenantLegacyRouteScopeAndArchive(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	first := caseFixture(t, f)
	second, err := f.repo.CreateFlightcase(ctx, f.tenant, f.actor, rental.FlightcaseCreate{OperationID: uuid.New(), Name: "Other case", Items: []rental.FlightcaseExpected{}})
	if err != nil {
		t.Fatal(err)
	}
	legacy := NewFlightcaseRepo(f.pool)
	items, err := legacy.GetItems(ctx, first.Snapshot.Case.ID, f.tenant)
	if err != nil || len(items) != 1 {
		t.Fatal(err)
	}
	if err = legacy.RemoveItem(ctx, items[0].ID, f.tenant, second.Snapshot.Case.ID); err == nil {
		t.Fatal("deleted item through wrong case")
	}
	foreign := uuid.New()
	foreignTenant := uuid.New()
	if _, err = f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'Foreign','available','operational',1,1,true)`, foreign, foreignTenant); err != nil {
		t.Fatal(err)
	}
	if err = legacy.AddItem(ctx, &domain.FlightcaseItem{ID: uuid.New(), FlightcaseID: first.Snapshot.Case.ID, EquipmentID: foreign, Quantity: 1}); err == nil {
		t.Fatal("cross tenant item accepted")
	}
	_, err = f.repo.FlightcaseSnapshot(ctx, foreignTenant, first.Snapshot.Case.ID)
	if err == nil {
		t.Fatal("foreign case read")
	}
	bad := rental.FlightcaseCreate{OperationID: uuid.New(), Name: "Rolled back", Barcode: "ROLLBACK", Items: []rental.FlightcaseExpected{{EquipmentID: f.equipment, Quantity: 1}, {EquipmentID: foreign, Quantity: 1}}}
	_, err = f.repo.CreateFlightcase(ctx, f.tenant, f.actor, bad)
	if err == nil {
		t.Fatal("foreign create accepted")
	}
	var count int
	if err = f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM flightcases WHERE barcode='ROLLBACK'`).Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
	snapshot, err := f.repo.FlightcaseSnapshot(ctx, f.tenant, first.Snapshot.Case.ID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Case.Revision != first.Snapshot.Case.Revision {
		t.Fatal("failed operations mutated case")
	}
	q := int64(3)
	report, err := f.repo.CheckFlightcase(ctx, f.tenant, f.actor, snapshot.Case.ID, checkCommand(*snapshot, &q))
	if err != nil {
		t.Fatal(err)
	}
	if err = legacy.Delete(ctx, snapshot.Case.ID, f.tenant); err != nil {
		t.Fatal(err)
	}
	archived, err := f.repo.FlightcaseSnapshot(ctx, f.tenant, snapshot.Case.ID)
	if err != nil || archived.Case.IsActive || archived.Case.Revision <= snapshot.Case.Revision {
		t.Fatal(err, archived)
	}
	preserved, err := f.repo.FlightcaseReport(ctx, f.tenant, snapshot.Case.ID, report.ID)
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, report, preserved)
	if _, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, snapshot.Case.ID, checkCommand(*archived, &q)); err == nil {
		t.Fatal("archived check accepted")
	}
}
func TestFlightcaseResolveConcurrentFenceAndChangedOwner(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	created := caseFixture(t, f)
	id := created.Snapshot.Case.ID
	q := int64(3)
	for i := 0; i < 8; i++ {
		c := checkCommand(created.Snapshot, &q)
		resolve := caseResolve(&id, "check", c)
		var report *rental.FlightcaseReport
		var resolution *rental.FlightcaseResolution
		var executeErr, resolveErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); report, executeErr = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c) }()
		go func() {
			defer wg.Done()
			resolution, resolveErr = f.repo.ResolveFlightcaseOperation(ctx, f.tenant, f.actor, c.OperationID, resolve)
		}()
		wg.Wait()
		if resolveErr != nil {
			t.Fatal(resolveErr)
		}
		retry, err := f.repo.ResolveFlightcaseOperation(ctx, f.tenant, f.actor, c.OperationID, resolve)
		if err != nil {
			t.Fatal(err)
		}
		sameResolution(t, resolution, retry)
		if resolution.Outcome == "accepted" {
			if executeErr != nil || report == nil {
				t.Fatal(executeErr)
			}
		} else {
			requireConflict(t, executeErr)
			_, err = f.repo.CheckFlightcase(ctx, f.tenant, f.actor, id, c)
			requireConflict(t, err)
		}
		_, err = f.repo.ResolveFlightcaseOperation(ctx, f.tenant, uuid.New(), c.OperationID, resolve)
		requireConflict(t, err)
	}
	create := rental.FlightcaseCreate{OperationID: uuid.New(), Name: "Never created", Items: []rental.FlightcaseExpected{}}
	resolution, err := f.repo.ResolveFlightcaseOperation(ctx, f.tenant, f.actor, create.OperationID, caseResolve(nil, "create", create))
	if err != nil || resolution.Outcome != "cancelled" {
		t.Fatal(err)
	}
	_, err = f.repo.CreateFlightcase(ctx, f.tenant, f.actor, create)
	requireConflict(t, err)
}
