package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"testing"
	"time"
)

func availabilityDay(offset int) time.Time {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day()+offset, 0, 0, 0, 0, time.UTC)
}
func (f *rentalFixture) dated(t *testing.T, quantity int, from, to time.Time) rental.Allocation {
	t.Helper()
	c := f.command(rental.Allocate, quantity)
	p := uuid.New()
	c.ProjectID = &p
	c.StartsAt = &from
	c.EndsAt = &to
	return f.must(t, c).Allocation
}
func (f *rentalFixture) availability(t *testing.T, from, to time.Time) *domain.EquipmentAvailability {
	t.Helper()
	result, err := NewAvailabilityRepo(f.pool).GetEquipmentAvailability(context.Background(), f.tenant, f.equipment, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Intervals) == 0 || !result.Intervals[0].From.Equal(from) || !result.Intervals[len(result.Intervals)-1].To.Equal(to) {
		t.Fatal("incomplete interval coverage")
	}
	for i, v := range result.Intervals {
		if !v.To.After(v.From) || v.Available < 0 || v.Reserved < 0 || (i > 0 && !result.Intervals[i-1].To.Equal(v.From)) {
			t.Fatal("invalid interval coverage")
		}
	}
	return result
}

// Several devices are read together; none may pick up stock, bookings or holds
// of another one, and every one keeps its own period and place.
func TestAvailabilityOfSeveralDevicesKeepsThemApart(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	booked := f.equipment
	f.dated(t, 4, availabilityDay(3), availabilityDay(5))
	idle := uuid.New()
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES ($1,$2,'Idle','available','operational',7,7,true)`, idle, f.tenant); err != nil {
		t.Fatal(err)
	}
	f.equipment = idle
	f.dated(t, 2, availabilityDay(20), availabilityDay(21))
	repo := NewAvailabilityRepo(f.pool)
	windows := []domain.EquipmentWindow{{EquipmentID: idle, From: availabilityDay(3), To: availabilityDay(4)}, {EquipmentID: booked, From: availabilityDay(4), To: availabilityDay(8)}}
	result, err := repo.GetEquipmentAvailabilities(ctx, f.tenant, windows)
	if err != nil || len(result) != 2 {
		t.Fatalf("%+v %v", result, err)
	}
	if a := result[0]; a.EquipmentID != idle || a.EquipmentName != "Idle" || a.Capacity != 7 || a.Available != 7 || len(a.Bookings) != 0 || !a.To.Equal(availabilityDay(4)) {
		t.Fatalf("idle device: %+v", a)
	}
	if a := result[1]; a.EquipmentID != booked || a.Capacity != 10 || a.Available != 6 || len(a.Bookings) != 1 || !a.To.Equal(availabilityDay(8)) {
		t.Fatalf("booked device: %+v", a)
	}
	if _, err = repo.GetEquipmentAvailabilities(ctx, f.tenant, append(windows, domain.EquipmentWindow{EquipmentID: uuid.New(), From: availabilityDay(3), To: availabilityDay(4)})); err == nil {
		t.Fatal("unknown device accepted")
	}
}
func TestAvailabilityPeakAdjacencyReleaseAndAdmissionScope(t *testing.T) {
	f := rentalTest(t, 10)
	f.dated(t, 8, availabilityDay(-10), availabilityDay(-8))
	start, mid, end := availabilityDay(3), availabilityDay(5), availabilityDay(7)
	first := f.dated(t, 6, start, mid)
	f.dated(t, 6, mid, end)
	f.dated(t, 2, start, end)
	result := f.availability(t, start, end)
	if result.Reserved != 8 || result.Available != 2 || len(result.Bookings) != 3 {
		t.Fatalf("disjoint commitments summed: %+v", result)
	}
	release := f.command(rental.Release, 0)
	release.ProjectID = &first.ProjectID
	release.AllocationID = &first.ID
	f.must(t, release)
	result = f.availability(t, start, mid)
	if result.Reserved != 2 || result.Available != 8 {
		t.Fatal("released allocation still blocks")
	}
	// Stock shrink creates an intentional conflict; an unrelated later request
	// remains admissible, matching its displayed interval capacity.
	f.mustStock(t, f.reconcile(t, 5, 5, 0))
	result = f.availability(t, mid, end)
	if result.Available != 0 || result.Reserved != 8 {
		t.Fatal("shortage hidden")
	}
	later := availabilityDay(12)
	result = f.availability(t, later, later.Add(24*time.Hour))
	if result.Available != 5 {
		t.Fatal("unrelated conflict leaked into future")
	}
	f.dated(t, 5, later, later.Add(24*time.Hour))
	// Also ignore unrelated future conflicts for a preceding booking.
	before := availabilityDay(1)
	f.dated(t, 5, before, before.Add(24*time.Hour))
}

func TestAvailabilityOverviewIncludesMoreThan500Equipment(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	typeID := uuid.New()
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment_types(id,tenant_id,name) VALUES($1,$2,'Large pool')`, typeID, f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET equipment_type_id=$1 WHERE tenant_id=$2`, typeID, f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active,equipment_type_id) SELECT gen_random_uuid(),$1,'Pool stock','available','operational',1,1,true,$2 FROM generate_series(1,500)`, f.tenant, typeID); err != nil {
		t.Fatal(err)
	}
	result, err := NewAvailabilityRepo(f.pool).GetTypeAvailability(ctx, f.tenant, domain.AvailabilityFilter{From: availabilityDay(1), To: availabilityDay(2)})
	if err != nil || len(result) != 1 || result[0].TotalQuantity != 501 || result[0].Available != 501 {
		t.Fatalf("overview lost rows: %+v %v", result, err)
	}
}
func TestAvailabilityOverdueReturnsPreparedAndTenant(t *testing.T) {
	f := rentalTest(t, 6)
	a := f.dated(t, 4, availabilityDay(-4), availabilityDay(-2))
	out := f.command(rental.Checkout, 3)
	out.ProjectID = &a.ProjectID
	out.AllocationID = &a.ID
	f.must(t, out)
	bind := f.packing(a.ID)
	bind.ProjectID = a.ProjectID
	f.mustPacking(t, bind)
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 4))
	result := f.availability(t, availabilityDay(3), availabilityDay(4))
	if result.Reserved != 4 || result.Available != 2 || result.PreparedRemaining != 1 || len(result.Bookings) != 1 || !result.Bookings[0].Overdue || result.Bookings[0].EffectiveEnd != nil {
		t.Fatal("overdue or preparation miscounted")
	}
	ret := f.command(rental.Checkin, 1)
	ret.ProjectID = &a.ProjectID
	ret.AllocationID = &a.ID
	ret.Disposition = rental.Damaged
	f.must(t, ret)
	result = f.availability(t, availabilityDay(3), availabilityDay(4))
	if result.Capacity != 5 || result.Reserved != 3 || result.QuantityOutstanding != 2 || result.Available != 2 {
		t.Fatal("damaged return double-counted")
	}
	ret.OperationID = uuid.New()
	ret.Quantity = 2
	ret.Disposition = rental.Serviceable
	f.must(t, ret)
	result = f.availability(t, availabilityDay(3), availabilityDay(4))
	if result.Reserved != 0 || result.Available != 5 {
		t.Fatal("fully returned overdue remains extended")
	}
	if _, err := NewAvailabilityRepo(f.pool).GetEquipmentAvailability(context.Background(), uuid.New(), f.equipment, availabilityDay(3), availabilityDay(4)); err == nil {
		t.Fatal("foreign tenant read allowed")
	}
}
func TestAvailabilityTypePoolsConcurrentRowCapacity(t *testing.T) {
	f := rentalTest(t, 4)
	other := addCountEquipment(t, f, 4)
	typeID := uuid.New()
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment_types(id,tenant_id,name) VALUES($1,$2,'Pool')`, typeID, f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET equipment_type_id=$1 WHERE tenant_id=$2`, typeID, f.tenant); err != nil {
		t.Fatal(err)
	}
	start, mid, end := availabilityDay(2), availabilityDay(3), availabilityDay(4)
	f.dated(t, 4, start, mid)
	original := f.equipment
	f.equipment = other
	f.dated(t, 4, mid, end)
	f.equipment = original
	result, err := NewAvailabilityRepo(f.pool).GetTypeAvailability(ctx, f.tenant, domain.AvailabilityFilter{From: start, To: end})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].Available != 4 || result[0].Reserved != 4 || result[0].Capacity != 8 {
		t.Fatalf("pooled minima wrong: %+v", result)
	}
	// A hold on one row cannot be offset by treating its reservations as negative
	// capacity of a different row.
	command := f.reconcile(t, 4, 4, 0)
	command.ServiceState = stockText("maintenance")
	f.mustStock(t, command)
	result, err = NewAvailabilityRepo(f.pool).GetTypeAvailability(ctx, f.tenant, domain.AvailabilityFilter{From: start, To: end})
	if err != nil || result[0].Available != 0 || result[0].InMaintenance != 4 {
		t.Fatal("maintenance pool projection wrong", err)
	}
}
func TestAvailabilityTransferNoInventedETAAndInconsistentStock(t *testing.T) {
	f := rentalTest(t, 5)
	a, b := uuid.New(), uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 5))
	order := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 3})
	f.mustTransfer(t, order.TransferID, f.transferCommand(t, order.TransferID, "dispatch"))
	from, to := availabilityDay(200), availabilityDay(201)
	result := f.availability(t, from, to)
	if result.Capacity != 2 || result.Available != 2 || result.InTransit != 3 {
		t.Fatal("invented transit ETA")
	}
	f.mustTransfer(t, order.TransferID, f.transferCommand(t, order.TransferID, "resolve_loss", rental.TransferReceiptLine{LineID: order.Lines[0].ID, Quantity: countNumber(1)}))
	result = f.availability(t, from, to)
	if result.TotalQty != 4 || result.InTransit != 2 || result.Available != 2 {
		t.Fatal("loss manufactured availability")
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET is_active=false WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	result = f.availability(t, from, to)
	if result.Available != 0 || result.IsActive {
		t.Fatal("inactive stock available")
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET is_active=true,quantity_total=7 WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	result = f.availability(t, from, to)
	if result.Available != 0 || !result.ReconciliationRequired {
		t.Fatal("inconsistent stock advertised")
	}
}
