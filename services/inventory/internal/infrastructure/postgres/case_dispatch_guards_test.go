package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"reflect"
	"sync"
	"testing"
)

func TestCaseDispatchResolveRaceAndCrossFamilyFence(t *testing.T) {
	f := rentalTest(t, 10)
	r := newDispatch(t, f, 3)
	id := r.Dispatch.ID
	ctx := context.Background()
	c := caseCommand(r.Dispatch, "prepare")
	raw, _ := json.Marshal(c)
	request := rental.CaseDispatchResolve{TargetID: &id, Action: "prepare", Command: raw}
	var wg sync.WaitGroup
	var executed *rental.CaseDispatchReceipt
	var executionError error
	var resolution *rental.CaseDispatchResolution
	var resolutionError error
	wg.Add(2)
	go func() {
		defer wg.Done()
		executed, executionError = f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &id, "prepare", raw, allowLocation)
	}()
	go func() {
		defer wg.Done()
		resolution, resolutionError = f.repo.ResolveCaseDispatch(ctx, f.tenant, f.actor, c.OperationID, request)
	}()
	wg.Wait()
	if resolutionError != nil {
		t.Fatal(resolutionError)
	}
	if resolution.Outcome == "accepted" {
		// As JSON: a time read from the database and one from a receipt differ in their time zone pointer.
		want, _ := json.Marshal(executed)
		got, _ := json.Marshal(resolution.Receipt)
		if executionError != nil || string(want) != string(got) {
			t.Fatalf("accepted resolution mismatch: %v\n%s\n%s", executionError, want, got)
		}
	} else {
		requireConflict(t, executionError)
		if f.stock(t).PreparedRemaining != 0 {
			t.Fatal("cancelled prepare changed stock claims")
		}
	}
	retry, e := f.repo.ResolveCaseDispatch(ctx, f.tenant, f.actor, c.OperationID, request)
	if e != nil || !reflect.DeepEqual(resolution, retry) {
		t.Fatal("resolution unstable", e)
	}
	_, e = f.repo.ResolveCaseDispatch(ctx, f.tenant, uuid.New(), c.OperationID, request)
	requireConflict(t, e)
	cancelled := caseCommand(r.Dispatch, "cancel")
	cancelRaw, _ := json.Marshal(cancelled)
	fence, e := f.repo.ResolveCaseDispatch(ctx, f.tenant, f.actor, cancelled.OperationID, rental.CaseDispatchResolve{TargetID: &id, Action: "cancel", Command: cancelRaw})
	if e != nil || fence.Outcome != "cancelled" {
		t.Fatal(e)
	}
	_, e = f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &id, "cancel", cancelRaw, allowLocation)
	requireConflict(t, e)
	generic := f.command(rental.Checkout, 1)
	generic.OperationID = cancelled.OperationID
	_, e = f.execute(generic)
	requireConflict(t, e)
	wc := f.warehouse(t, rental.ReceiveStock, 1, nil)
	wc.OperationID = cancelled.OperationID
	_, e = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, wc, allowLocation)
	requireConflict(t, e)
	foreign, total, e := f.repo.CaseDispatchList(ctx, uuid.New(), nil, nil, 1, 20)
	if e != nil || total != 0 || len(foreign) != 0 {
		t.Fatal("tenant leak")
	}
}
func TestCaseDispatchConcurrentIssueAndAllocationProtection(t *testing.T) {
	f := rentalTest(t, 10)
	r := preparedDispatch(t, f)
	q := int64(3)
	r = checkDispatch(t, f, r, &q)
	ctx := context.Background()
	c := caseCommand(r.Dispatch, "checkout")
	c.CheckID = &r.Dispatch.Check.ID
	c.CheckSHA256 = r.Dispatch.Check.SHA256
	c.AcknowledgedWarningIDs = []string{}
	c.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: f.stock(t).StockRevision}}
	raw, _ := json.Marshal(c)
	reduce := f.command(rental.Allocate, 2)
	_, e := f.execute(reduce)
	requireConflict(t, e)
	_, e = f.execute(f.command(rental.Release, 0))
	requireConflict(t, e)
	packing := rental.PackingCommand{OperationID: uuid.New(), Action: rental.BindPacking, ItemID: uuid.New(), PacklistID: uuid.New(), ProjectID: f.project, AllocationID: r.Dispatch.Lines[0].AllocationID}
	_, e = f.repo.ExecutePacking(ctx, f.tenant, f.actor, packing, allowLocation, func(context.Context, uuid.UUID, uuid.UUID) error { return nil })
	requireConflict(t, e)
	var wg sync.WaitGroup
	results := make(chan *rental.CaseDispatchReceipt, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &r.Dispatch.ID, "checkout", raw, allowLocation)
			results <- v
			errs <- e
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	var first *rental.CaseDispatchReceipt
	for v := range results {
		if first == nil {
			first = v
		} else if !reflect.DeepEqual(first, v) {
			t.Fatal("concurrent replay unstable")
		}
	}
	if f.stock(t).QuantityOutstanding != 3 {
		t.Fatal("double issue")
	}
	changed := c
	changed.OperationID = uuid.New()
	b, _ := json.Marshal(changed)
	_, e = f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &r.Dispatch.ID, "checkout", b, allowLocation)
	requireConflict(t, e)
}
func TestCaseDispatchUnknownObservationNoAutomaticQuantity(t *testing.T) {
	f := rentalTest(t, 10)
	r := preparedDispatch(t, f)
	ctx := context.Background()
	_, e := f.pool.Exec(ctx, `UPDATE equipment SET barcode='KNOWN' WHERE id=$1`, f.equipment)
	if e != nil {
		t.Fatal(e)
	}
	// Updating identity invalidates the old preparation; cancel and start a new one.
	dispatchExec(t, f, &r.Dispatch.ID, "cancel", caseCommand(r.Dispatch, "cancel"))
	s, e := f.repo.FlightcaseSnapshot(ctx, f.tenant, r.Dispatch.CaseID)
	if e != nil {
		t.Fatal(e)
	}
	create := rental.CaseDispatchCreate{OperationID: uuid.New(), CaseID: s.Case.ID, ProjectID: f.project, ExpectedCaseRevision: s.Case.Revision, Lines: []rental.CaseDispatchPlanLine{r.Dispatch.Lines[0].CaseDispatchPlanLine}}
	r = dispatchExec(t, f, nil, "create", create)
	r = dispatchExec(t, f, &r.Dispatch.ID, "prepare", caseCommand(r.Dispatch, "prepare"))
	q := int64(3)
	c := caseCommand(r.Dispatch, "check")
	c.Measurements = []rental.FlightcaseMeasured{{EquipmentID: f.equipment, Quantity: &q}}
	c.Observations = []rental.FlightcaseObservation{{Kind: "barcode", Value: "KNOWN", EquipmentID: &f.equipment}, {Kind: "barcode", Value: "KNOWN", EquipmentID: &f.equipment}}
	r = dispatchExec(t, f, &r.Dispatch.ID, "check", c)
	if !r.Dispatch.Check.Eligible || *r.Dispatch.Check.Measurements[0].Quantity != 3 {
		t.Fatal("repeated scan changed quantity")
	}
	c = caseCommand(r.Dispatch, "check")
	c.Measurements = []rental.FlightcaseMeasured{{EquipmentID: f.equipment, Quantity: &q}}
	c.Observations = []rental.FlightcaseObservation{{Kind: "barcode", Value: "UNKNOWN"}}
	r = dispatchExec(t, f, &r.Dispatch.ID, "check", c)
	if r.Dispatch.Check.Eligible {
		t.Fatal("unknown accepted")
	}
}
