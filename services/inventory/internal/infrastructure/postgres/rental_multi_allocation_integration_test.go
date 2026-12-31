package postgres

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func TestRentalAggregateCheckoutAndPartialReturnAcrossSourceLines(t *testing.T) {
	f := rentalTest(t, 4)
	a := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 2)
	b := f.requirement(rental.RequirementPacklist, rental.RequirementConfirmed, 2)
	b.StartsAt = a.StartsAt
	b.EndsAt = a.EndsAt
	f.mustRequirement(t, a)
	f.mustRequirement(t, b)
	out := f.command(rental.Checkout, 4)
	result := f.must(t, out)
	if result.QuantityAvailable != 0 || result.Allocation.SourceKind != "aggregate" || result.Allocation.CheckedOut != 4 || result.Allocation.Outstanding != 4 {
		t.Fatalf("bad aggregate checkout: %+v", result)
	}
	retry := f.must(t, out)
	if retry.Allocation.ID != result.Allocation.ID || retry.Allocation.CheckedOut != 4 {
		t.Fatal("aggregate retry changed custody")
	}
	back := f.command(rental.Checkin, 3)
	back.ProjectID = nil
	back.Disposition = rental.Serviceable
	returned := f.must(t, back)
	if returned.QuantityAvailable != 3 || returned.Allocation.Outstanding != 1 || returned.Allocation.Returned != 3 {
		t.Fatalf("bad aggregate partial return: %+v", returned)
	}
	var details []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT payload FROM rental_outbox WHERE operation_id=$1`, back.OperationID).Scan(&details); err != nil {
		t.Fatal(err)
	}
	var audit struct {
		Effects []allocationEffect `json:"allocation_effects"`
	}
	if err := json.Unmarshal(details, &audit); err != nil {
		t.Fatal(err)
	}
	if len(audit.Effects) != 2 {
		t.Fatal("missing per-line movement audit")
	}
	sum := 0
	for _, effect := range audit.Effects {
		sum += effect.Quantity
		if effect.Before.Outstanding-effect.After.Outstanding != effect.Quantity {
			t.Fatal("audit cannot reconstruct return distribution")
		}
	}
	if sum != 3 {
		t.Fatal("wrong audited aggregate quantity")
	}
	rows, err := f.repo.List(context.Background(), f.tenant, f.project, true)
	if err != nil {
		t.Fatal(err)
	}
	outstanding := 0
	for _, row := range rows {
		outstanding += row.Outstanding
	}
	if outstanding != 1 {
		t.Fatal("line balances do not match partial return")
	}
}

func TestRentalExplicitAllocationSelectorAndProjectInference(t *testing.T) {
	f := rentalTest(t, 3)
	a := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 1)
	b := f.requirement(rental.RequirementPacklist, rental.RequirementConfirmed, 1)
	ar, br := f.mustRequirement(t, a), f.mustRequirement(t, b)
	out := f.command(rental.Checkout, 1)
	out.AllocationID = ar.Requirement.AllocationID
	r := f.must(t, out)
	if r.Allocation.ID != *ar.Requirement.AllocationID {
		t.Fatal("selector moved another line")
	}
	wrong := f.command(rental.Checkin, 1)
	wrong.AllocationID = br.Requirement.AllocationID
	wrong.Disposition = rental.Serviceable
	_, err := f.execute(wrong)
	requireConflict(t, err)
	otherProject := uuid.New()
	wrong.ProjectID = &otherProject
	wrong.AllocationID = ar.Requirement.AllocationID
	_, err = f.execute(wrong)
	requireConflict(t, err)
	missing := uuid.New()
	wrong.ProjectID = &f.project
	wrong.AllocationID = &missing
	_, err = f.execute(wrong)
	requireConflict(t, err)
	// Multiple lines of this project must infer one distinct project.
	out.OperationID = uuid.New()
	out.AllocationID = br.Requirement.AllocationID
	f.must(t, out)
	back := f.command(rental.Checkin, 1)
	back.ProjectID = nil
	back.AllocationID = ar.Requirement.AllocationID
	back.Disposition = rental.Serviceable
	r = f.must(t, back)
	if r.Allocation.ID != *ar.Requirement.AllocationID || r.Allocation.ProjectID != f.project {
		t.Fatal("explicit return selector failed project inference")
	}
	back.OperationID = uuid.New()
	back.AllocationID = nil
	f.must(t, back)
}

func TestRentalAggregateFailureRollsBackEveryLine(t *testing.T) {
	f := rentalTest(t, 3)
	a := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 1)
	b := f.requirement(rental.RequirementPacklist, rental.RequirementConfirmed, 1)
	f.mustRequirement(t, a)
	f.mustRequirement(t, b)
	_, err := f.execute(f.command(rental.Checkout, 3))
	requireConflict(t, err)
	var checked, available int
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT SUM(checked_out) FROM rental_allocations),quantity_available FROM equipment WHERE id=$1`, f.equipment).Scan(&checked, &available); err != nil {
		t.Fatal(err)
	}
	if checked != 0 || available != 3 {
		t.Fatal("insufficient aggregate balance left partial checkout")
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox ADD CONSTRAINT fail_multi_checkout CHECK(event_type<>'rental.checkout')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.execute(f.command(rental.Checkout, 2)); err == nil {
		t.Fatal("expected outbox failure")
	}
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT SUM(checked_out) FROM rental_allocations),quantity_available FROM equipment WHERE id=$1`, f.equipment).Scan(&checked, &available); err != nil {
		t.Fatal(err)
	}
	if checked != 0 || available != 3 {
		t.Fatal("outbox failure left partial aggregate checkout")
	}
}
