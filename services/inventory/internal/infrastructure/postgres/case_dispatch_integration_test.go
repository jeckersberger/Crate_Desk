package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func dispatchExec(t *testing.T, f *rentalFixture, id *uuid.UUID, action string, c any) *rental.CaseDispatchReceipt {
	t.Helper()
	raw, _ := json.Marshal(c)
	r, e := f.repo.ExecuteCaseDispatch(context.Background(), f.tenant, f.actor, id, action, raw, allowLocation)
	if e != nil {
		t.Fatal(action, e)
	}
	return r
}
func newDispatch(t *testing.T, f *rentalFixture, q int64) *rental.CaseDispatchReceipt {
	t.Helper()
	cs := caseFixture(t, f)
	a := f.must(t, f.command(rental.Allocate, 10))
	c := rental.CaseDispatchCreate{OperationID: uuid.New(), CaseID: cs.Snapshot.Case.ID, ProjectID: f.project, ExpectedCaseRevision: cs.Snapshot.Case.Revision, Lines: []rental.CaseDispatchPlanLine{{EquipmentID: f.equipment, AllocationID: a.Allocation.ID, Quantity: q}}, Notes: "synthetic dispatch"}
	return dispatchExec(t, f, nil, "create", c)
}
func caseCommand(d *rental.CaseDispatch, action string) rental.CaseDispatchCommand {
	return rental.CaseDispatchCommand{OperationID: uuid.New(), Action: action, ExpectedRevision: d.Revision}
}
func preparedDispatch(t *testing.T, f *rentalFixture) *rental.CaseDispatchReceipt {
	r := newDispatch(t, f, 3)
	c := caseCommand(r.Dispatch, "prepare")
	return dispatchExec(t, f, &r.Dispatch.ID, "prepare", c)
}
func checkDispatch(t *testing.T, f *rentalFixture, r *rental.CaseDispatchReceipt, q *int64) *rental.CaseDispatchReceipt {
	c := caseCommand(r.Dispatch, "check")
	c.Measurements = []rental.FlightcaseMeasured{{EquipmentID: f.equipment, Quantity: q}}
	c.Observations = []rental.FlightcaseObservation{}
	return dispatchExec(t, f, &r.Dispatch.ID, "check", c)
}
func checkoutDispatch(t *testing.T, f *rentalFixture, r *rental.CaseDispatchReceipt) (*rental.CaseDispatchReceipt, rental.CaseDispatchCommand) {
	q := int64(3)
	r = checkDispatch(t, f, r, &q)
	c := caseCommand(r.Dispatch, "checkout")
	c.CheckID = &r.Dispatch.Check.ID
	c.CheckSHA256 = r.Dispatch.Check.SHA256
	c.AcknowledgedWarningIDs = []string{}
	c.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: f.stock(t).StockRevision}}
	return dispatchExec(t, f, &r.Dispatch.ID, "checkout", c), c
}
func TestCaseDispatchCycleBypassPartialReturnAndContainer(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	prepared := preparedDispatch(t, f)
	if f.stock(t).PreparedRemaining != 3 {
		t.Fatal("case preparation absent")
	}
	_, e := f.execute(f.command(rental.Checkout, 8))
	requireConflict(t, e)
	free := f.must(t, f.command(rental.Checkout, 2))
	if free.Allocation.Outstanding != 2 {
		t.Fatal("unrelated free quantity blocked")
	}
	issued, c := checkoutDispatch(t, f, prepared)
	if issued.Dispatch.Status != "checked_out" || len(issued.Movements) != 1 || issued.Movements[0].After.QuantityOutstanding != 5 || f.stock(t).PreparedRemaining != 0 {
		t.Fatal("invalid issue", issued)
	}
	raw, _ := json.Marshal(c)
	replay, e := f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &issued.Dispatch.ID, "checkout", raw, nil)
	if e != nil || !reflect.DeepEqual(issued, replay) {
		t.Fatal("lost reply not stable", e)
	}
	ret := f.command(rental.Checkin, 3)
	ret.Disposition = rental.Serviceable
	_, e = f.execute(ret)
	requireConflict(t, e)
	ret.Quantity = 2
	f.must(t, ret)
	r := caseCommand(issued.Dispatch, "return")
	r.Returns = []rental.CaseDispatchReturn{{EquipmentID: f.equipment, Quantity: 1, Disposition: rental.Damaged}}
	no := false
	r.ContainerReturned = &no
	r.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: f.stock(t).StockRevision}}
	partial := dispatchExec(t, f, &issued.Dispatch.ID, "return", r)
	if partial.Dispatch.Status != "checked_out" || partial.Dispatch.Lines[0].Outstanding != 2 || partial.Movements[0].After.QuantityBlocked != 1 {
		t.Fatal("partial return incorrect")
	}
	r = caseCommand(partial.Dispatch, "return")
	r.Returns = []rental.CaseDispatchReturn{{EquipmentID: f.equipment, Quantity: 2, Disposition: rental.Serviceable}}
	r.ContainerReturned = &no
	r.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: f.stock(t).StockRevision}}
	returned := dispatchExec(t, f, &issued.Dispatch.ID, "return", r)
	close := rental.ProjectCommand{OperationID: uuid.New(), ProjectID: f.project, Action: rental.CloseProject}
	_, e = f.repo.ExecuteProject(ctx, f.tenant, f.actor, close, allowLocation)
	requireConflict(t, e)
	yes := true
	r = caseCommand(returned.Dispatch, "return")
	r.Returns = []rental.CaseDispatchReturn{}
	r.ContainerReturned = &yes
	r.ExpectedStockRevisions = []rental.TransferStockRevision{}
	done := dispatchExec(t, f, &issued.Dispatch.ID, "return", r)
	if done.Dispatch.Status != "returned" || len(done.Movements) != 0 {
		t.Fatal("container accounting incorrect")
	}
	release := f.command(rental.Release, 0)
	f.must(t, release)
	if _, e = f.repo.ExecuteProject(ctx, f.tenant, f.actor, close, allowLocation); e != nil {
		t.Fatal(e)
	}
	if _, e = f.pool.Exec(ctx, `DELETE FROM case_dispatch_operations WHERE tenant_id=$1`, f.tenant); e == nil {
		t.Fatal("mutable history")
	}
	list, total, e := f.repo.CaseDispatchHistory(ctx, f.tenant, issued.Dispatch.ID, 1, 100)
	if e != nil || total != 7 || len(list) != 7 {
		t.Fatal(total, e)
	}
	if dir := os.Getenv("CASE_DISPATCH_WIRE_DIR"); dir != "" {
		if e = os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		b, _ := json.MarshalIndent(map[string]any{"prepared": prepared, "checked": list[2], "checkout_command": c, "checkout": issued, "partial_return": partial, "items_returned": returned, "returned": done}, "", "  ")
		if e = os.WriteFile(filepath.Join(dir, "case-dispatch-wire.json"), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestCaseDispatchPolicyTiersAndFreshIdentity(t *testing.T) {
	for _, level := range []string{"mandatory", "recommended", "optional"} {
		t.Run(level, func(t *testing.T) {
			f := rentalTest(t, 10)
			r := newDispatch(t, f, 1)
			d := r.Dispatch
			p := rental.CasePolicyCommand{OperationID: uuid.New(), ExpectedCaseRevision: d.Snapshot.Case.Revision, CaseType: "Tier test", Items: []rental.CasePolicyItem{{EquipmentID: f.equipment, RequirementLevel: level}}}
			dispatchExec(t, f, &d.CaseID, "policy", p)
			r = dispatchExec(t, f, &d.ID, "prepare", caseCommand(d, "prepare"))
			null := checkDispatch(t, f, r, nil)
			if null.Dispatch.Check.Eligible {
				t.Fatal("null means unmeasured")
			}
			q := int64(1)
			checked := checkDispatch(t, f, null, &q)
			report := checked.Dispatch.Check
			if report.Eligible != (level != "mandatory") {
				t.Fatal("tier eligibility", report)
			}
			if level == "recommended" && len(report.WarningIDs) != 1 {
				t.Fatal("warning missing")
			}
			if level == "recommended" {
				issue := caseCommand(checked.Dispatch, "checkout")
				issue.CheckID = &report.ID
				issue.CheckSHA256 = report.SHA256
				issue.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: f.stock(t).StockRevision}}
				issue.AcknowledgedWarningIDs = []string{}
				raw, _ := json.Marshal(issue)
				_, e := f.repo.ExecuteCaseDispatch(context.Background(), f.tenant, f.actor, &d.ID, "checkout", raw, allowLocation)
				requireConflict(t, e)
				issue.AcknowledgedWarningIDs = report.WarningIDs
				accepted := dispatchExec(t, f, &d.ID, "checkout", issue)
				if accepted.Movements[0].Quantity != 1 {
					t.Fatal("recommended deficit changed actual issue quantity")
				}
			}
			p.OperationID = uuid.New()
			p.ExpectedRevision = 1
			raw, _ := json.Marshal(p)
			_, e := f.repo.ExecuteCaseDispatch(context.Background(), f.tenant, f.actor, &d.CaseID, "policy", raw, nil)
			requireConflict(t, e)
			if level == "optional" {
				_, e = f.pool.Exec(context.Background(), `UPDATE equipment SET name='changed identity' WHERE id=$1`, f.equipment)
				if e != nil {
					t.Fatal(e)
				}
				c := caseCommand(checked.Dispatch, "check")
				c.Measurements = []rental.FlightcaseMeasured{{EquipmentID: f.equipment, Quantity: &q}}
				c.Observations = []rental.FlightcaseObservation{}
				raw, _ = json.Marshal(c)
				_, e = f.repo.ExecuteCaseDispatch(context.Background(), f.tenant, f.actor, &d.ID, "check", raw, nil)
				requireConflict(t, e)
			}
		})
	}
}
