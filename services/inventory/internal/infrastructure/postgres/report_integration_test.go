package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// allocation stores a finished or running rental directly, so it may lie in the past.
func (f *rentalFixture) allocation(t *testing.T, project uuid.UUID, issued, returned int, starts, ends string) {
	t.Helper()
	at := func(day string) *time.Time {
		if day == "" {
			return nil
		}
		value, err := time.ParseInLocation(time.DateOnly, day, rental.Berlin)
		if err != nil {
			t.Fatal(err)
		}
		return &value
	}
	_, err := f.pool.Exec(context.Background(), `INSERT INTO rental_allocations(id,tenant_id,project_id,equipment_id,quantity,checked_out,returned,starts_at,ends_at,status) VALUES($1,$2,$3,$4,$5,$5,$6,$7,$8,'checked_out')`,
		uuid.New(), f.tenant, project, f.equipment, issued, returned, at(starts), at(ends))
	if err != nil {
		t.Fatal(err)
	}
}

func (f *rentalFixture) usage(t *testing.T, from, to, today string) domain.EquipmentUsage {
	t.Helper()
	rows, err := f.repo.EquipmentUsage(context.Background(), f.tenant, from, to, today)
	if err != nil || len(rows) != 1 {
		t.Fatalf("usage: %+v %v", rows, err)
	}
	return rows[0]
}

func TestEquipmentUsageCountsUnitDaysWithinThePeriod(t *testing.T) {
	f := rentalTest(t, 4)
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET created_at='2025-01-01', rental_price_day=2500, purchase_price=99900 WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	// 10 to 12 March (exclusive end 13), two units returned.
	f.allocation(t, f.project, 2, 2, "2026-03-10", "2026-03-13")
	// Starts in February: only 1 and 2 March count. On 10 March nothing overlaps.
	f.allocation(t, uuid.New(), 1, 1, "2026-02-20", "2026-03-03")
	// Three more units on 12 March exceed the stock of four.
	f.allocation(t, uuid.New(), 3, 3, "2026-03-12", "2026-03-13")

	got := f.usage(t, "2026-03-01", "2026-03-31", "2026-06-01")
	want := domain.EquipmentUsage{EquipmentID: f.equipment, Name: "Rental test", IsActive: true, QuantityTotal: 4, RentalPriceDay: 2500, PurchasePrice: 99900,
		RentalDays: 2 + 2 + 2 + 4, PossibleDays: 4 * 31, Projects: 3}
	if got != want {
		t.Fatalf("march:\n%+v\n%+v", got, want)
	}
	if got := f.usage(t, "2026-04-01", "2026-04-30", "2026-06-01"); got.RentalDays != 0 || got.Projects != 0 || got.PossibleDays != 120 {
		t.Fatalf("april: %+v", got)
	}
	// The running month only offers the days until today.
	if got := f.usage(t, "2026-03-01", "2026-03-31", "2026-03-10"); got.PossibleDays != 40 || got.RentalDays != 4 {
		t.Fatalf("running month: %+v", got)
	}
	if rows, err := f.repo.EquipmentUsage(context.Background(), uuid.New(), "2026-03-01", "2026-03-31", "2026-06-01"); err != nil || len(rows) != 0 {
		t.Fatalf("foreign tenant: %+v %v", rows, err)
	}
}

func TestEquipmentUsageExtendsOverdueMaterialUntilToday(t *testing.T) {
	f := rentalTest(t, 4)
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET created_at='2025-01-01' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	// Two units for 1 and 2 March; one of them is still out on 5 March.
	f.allocation(t, f.project, 2, 1, "2026-03-01", "2026-03-03")
	if got := f.usage(t, "2026-03-01", "2026-03-31", "2026-03-05"); got.RentalDays != 2+5 || got.Projects != 1 {
		t.Fatalf("overdue: %+v", got)
	}
}

func TestEquipmentUsageUsesBookingsWithoutPlannedTime(t *testing.T) {
	f := rentalTest(t, 4)
	f.must(t, f.command(rental.Allocate, 2))
	f.must(t, f.command(rental.Checkout, 2))
	f.damagedReturn(t, 1, "Fader klemmt")
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(zone).Format(time.DateOnly)
	if got := f.usage(t, today, today, today); got.RentalDays != 2 || got.Damaged != 1 || got.Projects != 1 || got.PossibleDays != 4 {
		t.Fatalf("today: %+v", got)
	}

	list, err := f.repo.OutstandingRentals(context.Background(), f.tenant)
	if err != nil || len(list) != 1 || list[0].Quantity != 1 || list[0].EndsAt != nil || list[0].ProjectID != f.project || list[0].EquipmentName != "Rental test" {
		t.Fatalf("outstanding: %+v %v", list, err)
	}
}

func TestOutstandingRentalsIgnoreFutureAndReturnedMaterial(t *testing.T) {
	f := rentalTest(t, 9)
	late := uuid.New()
	f.allocation(t, late, 3, 1, "2026-03-01", "2026-03-03")
	f.allocation(t, uuid.New(), 2, 2, "2026-03-01", "2026-03-03")
	f.allocation(t, uuid.New(), 2, 0, "2026-03-01", time.Now().AddDate(1, 0, 0).Format(time.DateOnly))
	list, err := f.repo.OutstandingRentals(context.Background(), f.tenant)
	if err != nil || len(list) != 1 || list[0].ProjectID != late || list[0].Quantity != 2 || list[0].EndsAt == nil {
		t.Fatalf("outstanding: %+v %v", list, err)
	}
	if other, err := f.repo.OutstandingRentals(context.Background(), uuid.New()); err != nil || len(other) != 0 {
		t.Fatalf("foreign tenant: %+v %v", other, err)
	}
}
