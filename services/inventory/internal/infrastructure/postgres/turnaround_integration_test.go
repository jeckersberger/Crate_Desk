package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/rs/zerolog"
)

func (f *rentalFixture) buffered(t *testing.T, hours int) uuid.UUID {
	t.Helper()
	service := application.NewCategoryService(NewCategoryRepo(f.pool), zerolog.Nop())
	category, err := service.Create(context.Background(), f.tenant, application.CreateCategoryRequest{Name: "Ton " + uuid.NewString(), BufferHours: hours})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET category_id=$3 WHERE tenant_id=$1 AND id=$2`, f.tenant, f.equipment, category.ID); err != nil {
		t.Fatal(err)
	}
	return category.ID
}

func (f *rentalFixture) reserve(from, to time.Time, quantity int) error {
	_, err := f.repo.ExecuteRequirement(context.Background(), f.tenant, f.actor, rental.RequirementCommand{
		OperationID: uuid.New(), RequirementID: uuid.New(), ProjectID: uuid.New(), EquipmentID: f.equipment,
		Kind: rental.RequirementReservation, Quantity: quantity, StartsAt: from, EndsAt: to, Status: rental.RequirementConfirmed,
	}, func(context.Context, string, uuid.UUID) error { return nil })
	return err
}

func (f *rentalFixture) available(t *testing.T, from, to time.Time) (int64, int) {
	t.Helper()
	a, err := NewAvailabilityRepo(f.pool).GetEquipmentAvailability(context.Background(), f.tenant, f.equipment, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return a.Available, a.BufferHours
}

func TestCategoryBufferDefaultsToZeroAndIsTenantScoped(t *testing.T) {
	f := rentalTest(t, 1)
	service := application.NewCategoryService(NewCategoryRepo(f.pool), zerolog.Nop())
	ctx := context.Background()
	c, err := service.Create(ctx, f.tenant, application.CreateCategoryRequest{Name: "Licht"})
	if err != nil || c.BufferHours != 0 {
		t.Fatalf("default buffer: %+v %v", c, err)
	}
	hours := 12
	if _, err = service.Update(ctx, c.ID, uuid.New(), application.UpdateCategoryRequest{BufferHours: &hours}); err == nil {
		t.Fatal("foreign tenant changed the buffer")
	}
	if _, err = service.Update(ctx, c.ID, f.tenant, application.UpdateCategoryRequest{BufferHours: &hours}); err != nil {
		t.Fatal(err)
	}
	if c, err = service.GetByID(ctx, c.ID, f.tenant); err != nil || c.BufferHours != 12 {
		t.Fatalf("stored buffer: %+v %v", c, err)
	}
	for _, invalid := range []int{-1, application.MaxBufferHours + 1} {
		if _, err = service.Update(ctx, c.ID, f.tenant, application.UpdateCategoryRequest{BufferHours: &invalid}); err == nil {
			t.Fatalf("accepted buffer %d", invalid)
		}
	}
	// Without a buffer, back-to-back bookings stay possible.
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 10)
	if err = f.reserve(day, day.AddDate(0, 0, 1), 1); err != nil {
		t.Fatal(err)
	}
	if err = f.reserve(day.AddDate(0, 0, 1), day.AddDate(0, 0, 2), 1); err != nil {
		t.Fatal(err)
	}
}

func TestCategoryBufferSeparatesBookings(t *testing.T) {
	f := rentalTest(t, 1)
	f.buffered(t, 24)
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 10)
	if err := f.reserve(day, day.AddDate(0, 0, 1), 1); err != nil {
		t.Fatal(err)
	}
	requireConflict(t, f.reserve(day.AddDate(0, 0, 1), day.AddDate(0, 0, 2), 1))
	// The buffer of the new booking must also fit before an existing one.
	requireConflict(t, f.reserve(day.AddDate(0, 0, -1), day, 1))
	if free, hours := f.available(t, day.AddDate(0, 0, 1), day.AddDate(0, 0, 2)); free != 0 || hours != 24 {
		t.Fatalf("buffer day shown as free: %d (%d h)", free, hours)
	}
	if free, _ := f.available(t, day.AddDate(0, 0, 2), day.AddDate(0, 0, 3)); free != 1 {
		t.Fatalf("equipment must be free after the buffer: %d", free)
	}
	if err := f.reserve(day.AddDate(0, 0, 2), day.AddDate(0, 0, 3), 1); err != nil {
		t.Fatal(err)
	}
}

func TestBufferConfiguredLaterDoesNotStopAcceptedCheckout(t *testing.T) {
	f := rentalTest(t, 1)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	end := today.AddDate(0, 0, 1)
	allocate := f.command(rental.Allocate, 1)
	allocate.StartsAt, allocate.EndsAt = &today, &end
	f.must(t, allocate)
	if err := f.reserve(end, end.AddDate(0, 0, 1), 1); err != nil {
		t.Fatal(err)
	}
	f.buffered(t, 24)
	f.must(t, f.command(rental.Checkout, 1))
}

func TestReturnedEquipmentWaitsForItsBuffer(t *testing.T) {
	f := rentalTest(t, 3)
	f.buffered(t, 48)
	now := time.Now().UTC()
	f.must(t, f.command(rental.Allocate, 2))
	f.must(t, f.command(rental.Checkout, 2))
	good := f.command(rental.Checkin, 1)
	good.Disposition = rental.Serviceable
	f.must(t, good)
	f.must(t, good) // A retry must not double the turnaround.
	if free, _ := f.available(t, now, now.Add(24*time.Hour)); free != 1 {
		t.Fatalf("one returned unit is being prepared, one is still out: free=%d", free)
	}
	damaged := f.command(rental.Checkin, 1)
	damaged.Disposition = rental.Damaged
	f.must(t, damaged)
	// total 3, blocked 1, prepared 1: the damaged unit must not count twice.
	if free, _ := f.available(t, now, now.Add(24*time.Hour)); free != 1 {
		t.Fatalf("damaged unit counted twice: free=%d", free)
	}
	if free, _ := f.available(t, now.Add(72*time.Hour), now.Add(96*time.Hour)); free != 2 {
		t.Fatalf("damaged unit must stay blocked after the buffer: free=%d", free)
	}
	stock, err := f.repo.Stock(context.Background(), f.tenant, f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	quantity, revision := 1, stock.StockRevision
	if _, err = f.repo.ExecuteStock(context.Background(), f.tenant, f.actor, f.equipment, rental.StockCommand{OperationID: uuid.New(), Action: rental.ReleaseRepaired, ExpectedRevision: &revision, Quantity: &quantity, Reason: "Repariert"}); err != nil {
		t.Fatal(err)
	}
	if free, _ := f.available(t, now, now.Add(24*time.Hour)); free != 1 {
		t.Fatalf("repaired unit must still respect its buffer: free=%d", free)
	}
	if free, _ := f.available(t, now.Add(72*time.Hour), now.Add(96*time.Hour)); free != 3 {
		t.Fatalf("everything must be free after release and buffer: free=%d", free)
	}
}
