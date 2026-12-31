package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"testing"
)

func TestCaseDispatchAtomicMultiLineRollbackAndCAS(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	second := uuid.New()
	_, e := f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'Second synthetic','available','good',10,10,true)`, second, f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	caseCreate := rental.FlightcaseCreate{OperationID: uuid.New(), Name: "Two items", Barcode: "TWO", Items: []rental.FlightcaseExpected{{EquipmentID: f.equipment, Quantity: 3}, {EquipmentID: second, Quantity: 2}}}
	cs, e := f.repo.CreateFlightcase(ctx, f.tenant, f.actor, caseCreate)
	if e != nil {
		t.Fatal(e)
	}
	firstAllocation := f.must(t, f.command(rental.Allocate, 5))
	a := f.command(rental.Allocate, 5)
	a.EquipmentID = second
	secondAllocation := f.must(t, a)
	c := rental.CaseDispatchCreate{OperationID: uuid.New(), CaseID: cs.Snapshot.Case.ID, ProjectID: f.project, ExpectedCaseRevision: cs.Snapshot.Case.Revision, Lines: []rental.CaseDispatchPlanLine{{EquipmentID: f.equipment, AllocationID: firstAllocation.Allocation.ID, Quantity: 3}, {EquipmentID: second, AllocationID: secondAllocation.Allocation.ID, Quantity: 2}}}
	r := dispatchExec(t, f, nil, "create", c)
	r = dispatchExec(t, f, &r.Dispatch.ID, "prepare", caseCommand(r.Dispatch, "prepare"))
	q1, q2 := int64(3), int64(2)
	check := caseCommand(r.Dispatch, "check")
	check.Measurements = []rental.FlightcaseMeasured{{EquipmentID: f.equipment, Quantity: &q1}, {EquipmentID: second, Quantity: &q2}}
	check.Observations = []rental.FlightcaseObservation{}
	r = dispatchExec(t, f, &r.Dispatch.ID, "check", check)
	before := f.stock(t)
	secondStock, e := f.repo.Stock(ctx, f.tenant, second)
	if e != nil {
		t.Fatal(e)
	}
	issue := caseCommand(r.Dispatch, "checkout")
	issue.CheckID = &r.Dispatch.Check.ID
	issue.CheckSHA256 = r.Dispatch.Check.SHA256
	issue.AcknowledgedWarningIDs = []string{}
	issue.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: before.StockRevision}, {EquipmentID: second, ExpectedRevision: secondStock.StockRevision + 1}}
	raw, _ := json.Marshal(issue)
	_, e = f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &r.Dispatch.ID, "checkout", raw, allowLocation)
	requireConflict(t, e)
	if f.stock(t).QuantityAvailable != 10 {
		t.Fatal("partial issue on stale second row")
	}
	issue.ExpectedStockRevisions[1].ExpectedRevision--
	raw, _ = json.Marshal(issue)
	_, e = f.pool.Exec(ctx, `ALTER TABLE rental_outbox ADD CONSTRAINT reject_case_issue CHECK(event_type<>'case_dispatch.checkout')`)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &r.Dispatch.ID, "checkout", raw, allowLocation)
	if e == nil {
		t.Fatal("forced outbox failure accepted")
	}
	var children int
	if e = f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM rental_operations WHERE tenant_id=$1 AND operation_id IN ($2,$3)`, f.tenant, uuid.NewSHA1(issue.OperationID, []byte("case-movement:"+f.equipment.String())), uuid.NewSHA1(issue.OperationID, []byte("case-movement:"+second.String()))).Scan(&children); e != nil {
		t.Fatal(e)
	}
	if children != 0 || f.stock(t).QuantityAvailable != 10 || f.stock(t).PreparedRemaining != 3 {
		t.Fatal("rollback left child receipt or stock")
	}
	_, e = f.pool.Exec(ctx, `ALTER TABLE rental_outbox DROP CONSTRAINT reject_case_issue`)
	if e != nil {
		t.Fatal(e)
	}
	accepted := dispatchExec(t, f, &r.Dispatch.ID, "checkout", issue)
	if len(accepted.Movements) != 2 {
		t.Fatal("missing movement")
	}
}
func TestCaseDispatchSourceClaimsAndOldSQLGuards(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	location := uuid.New()
	_, e := f.pool.Exec(ctx, `INSERT INTO equipment_location_stock(tenant_id,equipment_id,location_id,quantity_available,quantity_blocked) VALUES($1,$2,$3,3,0)`, f.tenant, f.equipment, location)
	if e != nil {
		t.Fatal(e)
	}
	r := newDispatch(t, f, 3)
	replace := caseCommand(r.Dispatch, "replace")
	replace.Lines = []rental.CaseDispatchPlanLine{r.Dispatch.Lines[0].CaseDispatchPlanLine}
	replace.Lines[0].FromLocationID = &location
	r = dispatchExec(t, f, &r.Dispatch.ID, "replace", replace)
	r = dispatchExec(t, f, &r.Dispatch.ID, "prepare", caseCommand(r.Dispatch, "prepare"))
	generic := f.command(rental.Checkout, 1)
	generic.LocationID = &location
	_, e = f.execute(generic)
	requireConflict(t, e)
	generic.LocationID = nil
	generic.SourceUnassigned = true
	f.must(t, generic)
	destination := uuid.New()
	revision := f.stock(t).StockRevision
	move := rental.LocationCommand{OperationID: uuid.New(), Action: rental.MoveStock, ExpectedRevision: &revision, FromLocationID: &location, ToLocationID: &destination, Quantity: 1, StockClass: "available", Reason: "Synthetic relocation"}
	_, e = f.repo.ExecuteLocation(ctx, f.tenant, f.actor, f.equipment, move, allowLocation)
	requireConflict(t, e)
	transfer := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: location, ToLocationID: destination, StockClass: "available", Quantity: 1})
	ship := f.transferCommand(t, transfer.TransferID, "dispatch")
	_, e = f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, transfer.TransferID, ship, allowLocation)
	requireConflict(t, e)
	move.OperationID = uuid.New()
	move.FromLocationID = nil
	if _, e = f.repo.ExecuteLocation(ctx, f.tenant, f.actor, f.equipment, move, allowLocation); e != nil {
		t.Fatal("unbound relocation blocked", e)
	}
	_, e = f.pool.Exec(ctx, `UPDATE rental_allocations SET checked_out=8 WHERE tenant_id=$1 AND id=$2`, f.tenant, r.Dispatch.Lines[0].AllocationID)
	if e == nil {
		t.Fatal("legacy allocation bypass")
	}
	_, e = f.pool.Exec(ctx, `UPDATE rental_project_gates SET state='closed' WHERE tenant_id=$1 AND project_id=$2`, f.tenant, f.project)
	if e == nil {
		t.Fatal("legacy project close bypass")
	}
	// A second concrete case sharing the aggregate must not claim the same source stock.
	cs, e := f.repo.CreateFlightcase(ctx, f.tenant, f.actor, rental.FlightcaseCreate{OperationID: uuid.New(), Name: "Second case", Barcode: "SECOND", Items: []rental.FlightcaseExpected{{EquipmentID: f.equipment, Quantity: 1}}})
	if e != nil {
		t.Fatal(e)
	}
	create := rental.CaseDispatchCreate{OperationID: uuid.New(), CaseID: cs.Snapshot.Case.ID, ProjectID: f.project, ExpectedCaseRevision: cs.Snapshot.Case.Revision, Lines: []rental.CaseDispatchPlanLine{{EquipmentID: f.equipment, AllocationID: r.Dispatch.Lines[0].AllocationID, Quantity: 1, FromLocationID: &location}}}
	other := dispatchExec(t, f, nil, "create", create)
	c := caseCommand(other.Dispatch, "prepare")
	raw, _ := json.Marshal(c)
	_, e = f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &other.Dispatch.ID, "prepare", raw, allowLocation)
	requireConflict(t, e)
}
