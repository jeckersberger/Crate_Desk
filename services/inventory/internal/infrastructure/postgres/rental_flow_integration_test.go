package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func (f *rentalFixture) demand(id uuid.UUID, status string, revision int64, from, to time.Time) (*rental.RequirementResult, error) {
	return f.repo.ExecuteRequirement(context.Background(), f.tenant, f.actor, rental.RequirementCommand{
		OperationID: uuid.New(), RequirementID: id, ProjectID: f.project, EquipmentID: f.equipment, Kind: rental.RequirementReservation,
		Quantity: 1, StartsAt: from, EndsAt: to, Status: status, ExpectedRevision: revision,
	}, func(context.Context, string, uuid.UUID) error { return nil })
}

func (f *rentalFixture) assertFree(t *testing.T, step string, from, to time.Time, want int64) {
	t.Helper()
	if free, _ := f.available(t, from, to); free != want {
		t.Fatalf("%s: %d frei, erwartet %d", step, free, want)
	}
}

// TestRentalFlowFromDemandToRepairedReturn plays one unit through the complete
// process: demand, reservation, packing, issue, damaged return, repair release
// and preparation time.
func TestRentalFlowFromDemandToRepairedReturn(t *testing.T) {
	f := rentalTest(t, 1)
	f.buffered(t, 48)
	ctx := context.Background()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	tomorrow, later := today.AddDate(0, 0, 1), today.AddDate(0, 0, 10)
	demand := uuid.New()

	// Open demand holds no stock, the confirmed reservation does.
	if _, err := f.demand(demand, rental.RequirementPending, 0, today, tomorrow); err != nil {
		t.Fatal(err)
	}
	f.assertFree(t, "offener Bedarf", today, tomorrow, 1)
	confirmed, err := f.demand(demand, rental.RequirementConfirmed, 1, today, tomorrow)
	if err != nil {
		t.Fatal(err)
	}
	f.assertFree(t, "reserviert", today, tomorrow, 0)
	requireConflict(t, f.reserve(today, tomorrow, 1))
	requireConflict(t, f.reserve(tomorrow, tomorrow.AddDate(0, 0, 1), 1))

	allocation := *confirmed.Requirement.AllocationID
	bind := f.packing(allocation)
	f.mustPacking(t, bind)
	issue := f.command(rental.Checkout, 1)
	issue.AllocationID = &allocation
	_, err = f.execute(issue)
	requireConflict(t, err) // Unpacked material cannot leave the warehouse.
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 1))
	issue.OperationID = uuid.New()
	if out := f.must(t, issue); out.Allocation.Outstanding != 1 || out.QuantityAvailable != 0 {
		t.Fatalf("Ausgabe: %+v", out)
	}
	f.assertFree(t, "ausgegeben", today, tomorrow, 0)

	back := f.command(rental.Checkin, 1)
	back.AllocationID, back.Disposition, back.Notes = &allocation, rental.Damaged, "Stecker gebrochen"
	returned := f.must(t, back)
	if returned.QuantityBlocked != 1 || returned.QuantityAvailable != 0 || returned.Allocation.ReturnedDamaged != 1 || returned.Allocation.Outstanding != 0 {
		t.Fatalf("beschädigte Rücknahme: %+v", returned)
	}
	f.must(t, back) // The repeated command books nothing again.

	// Damaged material is not available, no matter how far in the future.
	f.assertFree(t, "beschädigt", today, tomorrow, 0)
	f.assertFree(t, "beschädigt, später", later, later.AddDate(0, 0, 1), 0)
	requireConflict(t, f.reserve(later, later.AddDate(0, 0, 1), 1))

	stock, err := f.repo.Stock(ctx, f.tenant, f.equipment)
	if err != nil || stock.Status != "damaged" {
		t.Fatalf("Gerätestatus: %+v %v", stock, err)
	}
	quantity, revision := 1, stock.StockRevision
	release := rental.StockCommand{OperationID: uuid.New(), Action: rental.ReleaseRepaired, ExpectedRevision: &revision, Quantity: &quantity, Reason: "Stecker ersetzt"}
	if _, err := f.repo.ExecuteStock(ctx, uuid.New(), f.actor, f.equipment, release); err == nil {
		t.Fatal("fremder Mandant hat das Gerät freigegeben")
	}
	if _, err := f.repo.ExecuteStock(ctx, f.tenant, f.actor, f.equipment, release); err != nil {
		t.Fatal(err)
	}

	// The release alone is not enough: the preparation time still runs.
	f.assertFree(t, "freigegeben, Rüstzeit läuft", today, tomorrow, 0)
	requireConflict(t, f.reserve(tomorrow, tomorrow.AddDate(0, 0, 1), 1))
	f.assertFree(t, "nach der Rüstzeit", later, later.AddDate(0, 0, 1), 1)
	if err := f.reserve(later, later.AddDate(0, 0, 1), 1); err != nil {
		t.Fatal(err)
	}
}
