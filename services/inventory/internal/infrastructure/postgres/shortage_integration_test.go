package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func (f *rentalFixture) requestOpen(t *testing.T, project uuid.UUID, from, to time.Time, quantity int) {
	t.Helper()
	_, err := f.repo.ExecuteRequirement(context.Background(), f.tenant, f.actor, rental.RequirementCommand{
		OperationID: uuid.New(), RequirementID: uuid.New(), ProjectID: project, EquipmentID: f.equipment,
		Kind: rental.RequirementReservation, Quantity: quantity, StartsAt: from, EndsAt: to, Status: rental.RequirementPending,
	}, func(context.Context, string, uuid.UUID) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
}

func TestShortagesCompareDemandWithRentableStock(t *testing.T) {
	f := rentalTest(t, 3)
	ctx := context.Background()
	repo := NewAvailabilityRepo(f.pool)
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 10)
	from, to := day.AddDate(0, 0, -5), day.AddDate(0, 0, 20)

	if err := f.reserve(day, day.AddDate(0, 0, 4), 2); err != nil {
		t.Fatal(err)
	}
	list, err := repo.ListShortages(ctx, f.tenant, from, to)
	if err != nil || len(list) != 0 {
		t.Fatalf("shortage invented for covered demand: %+v %v", list, err)
	}

	project := uuid.New()
	f.requestOpen(t, project, day.AddDate(0, 0, 2), day.AddDate(0, 0, 6), 3)
	if list, err = repo.ListShortages(ctx, f.tenant, from, to); err != nil || len(list) != 1 {
		t.Fatalf("missing shortage: %+v %v", list, err)
	}
	got := list[0]
	if got.EquipmentID != f.equipment || got.Capacity != 3 || got.Required != 5 || got.Missing != 2 || !got.From.Equal(day.AddDate(0, 0, 2)) || !got.To.Equal(day.AddDate(0, 0, 4)) || len(got.Projects) != 2 {
		t.Fatalf("wrong shortage: %+v", got)
	}
	for _, p := range got.Projects {
		if p.ProjectID == project && (p.Open != 3 || p.Confirmed != 0) || p.ProjectID != project && (p.Open != 0 || p.Confirmed != 2) {
			t.Fatalf("wrong project share: %+v", p)
		}
	}

	if list, err = repo.ListShortages(ctx, uuid.New(), from, to); err != nil || len(list) != 0 {
		t.Fatalf("foreign tenant sees shortages: %+v %v", list, err)
	}
	if list, err = repo.ListShortages(ctx, f.tenant, day.AddDate(0, 0, 10), to); err != nil || len(list) != 0 {
		t.Fatalf("shortage outside its period: %+v %v", list, err)
	}

	// The turnaround time after the first booking extends the shortage.
	f.buffered(t, 24)
	if list, err = repo.ListShortages(ctx, f.tenant, from, to); err != nil || len(list) != 1 || !list[0].To.Equal(day.AddDate(0, 0, 5)) {
		t.Fatalf("buffer ignored: %+v %v", list, err)
	}

	// Blocked stock makes a confirmed booking short as well.
	if _, err = f.pool.Exec(ctx, `UPDATE equipment SET quantity_blocked=2,quantity_available=1 WHERE tenant_id=$1 AND id=$2`, f.tenant, f.equipment); err != nil {
		t.Fatal(err)
	}
	if list, err = repo.ListShortages(ctx, f.tenant, day, day.AddDate(0, 0, 2)); err != nil || len(list) != 1 || list[0].Missing != 1 {
		t.Fatalf("blocked stock ignored: %+v %v", list, err)
	}
}
