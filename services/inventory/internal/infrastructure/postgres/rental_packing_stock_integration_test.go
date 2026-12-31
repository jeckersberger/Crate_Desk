package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

// Reservations may reuse equipment across disjoint dates, while physically
// prepared units cannot be on two packing benches at once.
func twoDatedPackingAllocations(t *testing.T, f *rentalFixture) (rental.PackingCommand, rental.Command) {
	t.Helper()
	first := f.command(rental.Allocate, 3)
	start, end := time.Now().UTC().Add(-2*time.Hour), time.Now().UTC().Add(-time.Hour)
	first.StartsAt, first.EndsAt = &start, &end
	a := f.must(t, first).Allocation
	bind := f.packing(a.ID)
	f.mustPacking(t, bind)
	second := f.command(rental.Allocate, 3)
	otherProject := uuid.New()
	second.ProjectID = &otherProject
	start2, end2 := end.Add(24*time.Hour), end.Add(48*time.Hour)
	second.StartsAt, second.EndsAt = &start2, &end2
	f.must(t, second)
	return bind, second
}

func TestRentalPackingCannotPrepareSamePhysicalUnitsTwice(t *testing.T) {
	f := rentalTest(t, 3)
	first, second := twoDatedPackingAllocations(t, f)
	rows, err := f.repo.List(context.Background(), f.tenant, *second.ProjectID, true)
	if err != nil || len(rows) != 1 {
		t.Fatalf("second allocation: %v", err)
	}
	other := f.packing(rows[0].ID)
	other.ProjectID = *second.ProjectID
	f.mustPacking(t, other)
	packed := packingNext(first, rental.SetPacked, 2)
	f.mustPacking(t, packed)
	_, err = f.executePacking(packingNext(other, rental.SetPacked, 2))
	requireConflict(t, err)
	f.mustPacking(t, packingNext(other, rental.SetPacked, 1))
	// Decreases remain possible even if an inspection blocks the whole item.
	if _, err = f.pool.Exec(context.Background(), `UPDATE equipment SET condition='damaged' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	f.mustPacking(t, packingNext(packed, rental.SetPacked, 1))
	_, err = f.executePacking(packingNext(packingNext(packed, rental.SetPacked, 1), rental.SetPacked, 2))
	requireConflict(t, err)
}

func TestRentalUnboundCheckoutPreservesOtherPreparedUnits(t *testing.T) {
	f := rentalTest(t, 3)
	bind, second := twoDatedPackingAllocations(t, f)
	packed := packingNext(bind, rental.SetPacked, 2)
	f.mustPacking(t, packed)
	issue := f.command(rental.Checkout, 2)
	issue.ProjectID = second.ProjectID
	_, err := f.execute(issue)
	requireConflict(t, err)
	issue.OperationID, issue.Quantity = uuid.New(), 1
	f.must(t, issue)
	f.mustPacking(t, packingNext(packed, rental.SetPacked, 1))
	issue.OperationID = uuid.New()
	f.must(t, issue)
	issue.OperationID = uuid.New()
	_, err = f.execute(issue)
	requireConflict(t, err)
}
