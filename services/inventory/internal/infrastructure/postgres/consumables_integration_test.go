package postgres

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func consumableTest(t *testing.T, total int) *rentalFixture {
	t.Helper()
	f := rentalTest(t, total)
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET kind='consumable',unit='Rolle' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *rentalFixture) balancedStock(t *testing.T) rental.StockSnapshot {
	t.Helper()
	s, err := f.repo.Stock(context.Background(), f.tenant, f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	if s.ReconciliationRequired {
		t.Fatalf("ledger inconsistent: %+v", s)
	}
	return *s
}

func requireQuantities(t *testing.T, s rental.StockSnapshot, total, available, blocked int64) {
	t.Helper()
	if s.QuantityTotal != total || s.QuantityAvailable != available || s.QuantityBlocked != blocked || s.QuantityOutstanding != 0 {
		t.Fatalf("want %d/%d/%d, got %+v", total, available, blocked, s)
	}
}

func TestConsumableIsUsedUpOnIssueAndLeftoverComesBack(t *testing.T) {
	f := consumableTest(t, 10)
	f.must(t, f.command(rental.Allocate, 6))
	issue := f.command(rental.Checkout, 6)
	issued := f.must(t, issue)
	if a := issued.Allocation; a.Outstanding != 0 || a.Consumed != 6 || a.CheckedOut != 6 || a.Status != "returned" {
		t.Fatalf("issue: %+v", a)
	}
	requireQuantities(t, f.balancedStock(t), 4, 4, 0)
	f.must(t, issue) // a repeated delivery must not consume again
	requireQuantities(t, f.balancedStock(t), 4, 4, 0)

	// Nothing is ever pending: the project may be closed right away.
	open, err := f.repo.List(context.Background(), f.tenant, f.equipment, false)
	if err != nil || len(open) != 0 {
		t.Fatalf("outstanding: %+v %v", open, err)
	}

	back := f.command(rental.Checkin, 2)
	back.Disposition = rental.Serviceable
	back.ProjectID = nil // the scanner does not always know the project
	result := f.must(t, back)
	if result.Allocation.Consumed != 4 || result.Allocation.Outstanding != 0 {
		t.Fatalf("leftover: %+v", result.Allocation)
	}
	requireQuantities(t, f.balancedStock(t), 6, 6, 0)

	spoiled := f.command(rental.Checkin, 1)
	spoiled.Disposition = rental.Damaged
	if a := f.must(t, spoiled).Allocation; a.Consumed != 3 || a.ReturnedDamaged != 1 || a.Returned != 5 {
		t.Fatalf("damaged leftover: %+v", a)
	}
	requireQuantities(t, f.balancedStock(t), 7, 6, 1)

	tooMuch := f.command(rental.Checkin, 4)
	tooMuch.Disposition = rental.Serviceable
	_, err = f.execute(tooMuch)
	requireConflict(t, err)
	requireQuantities(t, f.balancedStock(t), 7, 6, 1)
}

func TestConsumableMayBeUsedUpCompletely(t *testing.T) {
	f := consumableTest(t, 3)
	f.must(t, f.command(rental.Allocate, 3))
	f.must(t, f.command(rental.Checkout, 3))
	requireQuantities(t, f.balancedStock(t), 0, 0, 0)
	more := f.command(rental.Checkout, 1)
	more.SourceUnassigned = true
	_, err := f.execute(more)
	requireConflict(t, err)
	// A delivery makes it usable again.
	receive := rental.WarehouseCommand{OperationID: uuid.New(), Action: rental.ReceiveStock, ExpectedRevision: f.balancedStock(t).StockRevision, Quantity: 5, Condition: "operational", Reason: "Lieferung"}
	if _, err := f.repo.ExecuteWarehouse(context.Background(), f.tenant, f.actor, f.equipment, receive, nil); err != nil {
		t.Fatal(err)
	}
	requireQuantities(t, f.balancedStock(t), 5, 5, 0)
}

func TestConsumableReservationOutlastsItsPeriod(t *testing.T) {
	f := consumableTest(t, 10)
	at := func(days int) *time.Time { v := time.Now().UTC().AddDate(0, 0, days); return &v }
	first := f.command(rental.Allocate, 7)
	first.StartsAt, first.EndsAt = at(5), at(7)
	f.must(t, first)

	// Devices would be back by then, used material is not.
	other := uuid.New()
	second := f.command(rental.Allocate, 4)
	second.ProjectID, second.StartsAt, second.EndsAt = &other, at(30), at(31)
	_, err := f.execute(second)
	requireConflict(t, err)
	second.OperationID, second.Quantity = uuid.New(), 3
	f.must(t, second)

	// Taking something without a plan must not use up what is reserved.
	unplanned := f.command(rental.Checkout, 1)
	third := uuid.New()
	unplanned.ProjectID, unplanned.SourceUnassigned = &third, true
	_, err = f.execute(unplanned)
	requireConflict(t, err)

	// Reserved material can be issued early.
	planned := f.command(rental.Checkout, 7)
	f.must(t, planned)
	requireQuantities(t, f.balancedStock(t), 3, 3, 0)
	if s := f.balancedStock(t); len(s.Conflicts) != 0 {
		t.Fatalf("conflicts: %+v", s.Conflicts)
	}
}

func TestConsumableAtStoragePlace(t *testing.T) {
	f := consumableTest(t, 10)
	place := uuid.New()
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment_location_stock(tenant_id,equipment_id,location_id,quantity_available) VALUES($1,$2,$3,10)`, f.tenant, f.equipment, place); err != nil {
		t.Fatal(err)
	}
	f.must(t, f.command(rental.Allocate, 4))
	issue := f.command(rental.Checkout, 4)
	issue.LocationID = &place
	f.must(t, issue)
	back := f.command(rental.Checkin, 1)
	back.Disposition, back.LocationID = rental.Serviceable, &place
	f.must(t, back)
	s := f.balancedStock(t)
	requireQuantities(t, s, 7, 7, 0)
	if len(s.Locations) != 1 || s.Locations[0].QuantityAvailable != 7 || s.UnassignedAvailable != 0 {
		t.Fatalf("places: %+v", s)
	}
}

func TestKindUnitAndMinimumInMasterdata(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	change := func(changes map[string]any) (*domain.Equipment, error) {
		current, err := NewEquipmentRepo(f.pool).GetByID(ctx, f.equipment, f.tenant)
		if err != nil {
			t.Fatal(err)
		}
		raw := map[string]json.RawMessage{}
		for key, value := range changes {
			raw[key], _ = json.Marshal(value)
		}
		r, err := f.repo.UpdateEquipmentMetadataCommand(ctx, f.tenant, f.actor, f.equipment, domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: current.UpdatedAt.Format(time.RFC3339Nano), Changes: raw})
		return r.After, err
	}
	for name, bad := range map[string]map[string]any{
		"kind": {"kind": "gift"}, "empty unit": {"unit": " "}, "long unit": {"unit": "ein viel zu langer Name"}, "negative": {"minimum_stock": -1}, "null": {"minimum_stock": nil},
	} {
		if _, err := change(bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	f.must(t, f.command(rental.Allocate, 2))
	f.must(t, f.command(rental.Checkout, 2))
	_, err := change(map[string]any{"kind": "consumable"})
	requireConflict(t, err) // two pieces are still with the customer
	back := f.command(rental.Checkin, 2)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	after, err := change(map[string]any{"kind": "consumable", "unit": "Meter", "minimum_stock": 20})
	if err != nil || after.Kind != domain.KindConsumable || after.Unit != "Meter" || after.MinimumStock != 20 {
		t.Fatalf("%+v %v", after, err)
	}
	created, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, domain.CreateEquipmentCommand{OperationID: uuid.New(), Equipment: domain.EquipmentInput{Name: "Gewebeband", Kind: domain.KindConsumable, Unit: "Rolle", MinimumStock: 5}})
	if err != nil || created.Equipment.QuantityTotal != 0 || created.Equipment.Unit != "Rolle" {
		t.Fatalf("consumable without stock: %+v %v", created.Equipment, err)
	}
	if _, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, domain.CreateEquipmentCommand{OperationID: uuid.New(), Equipment: domain.EquipmentInput{Name: "Lampe"}}); err == nil {
		t.Fatal("device without stock accepted")
	}
}

func TestConsumableIsNotIssuedWithACase(t *testing.T) {
	f := rentalTest(t, 10)
	draft := newDispatch(t, f, 3)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET kind='consumable' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(caseCommand(draft.Dispatch, "prepare"))
	_, err := f.repo.ExecuteCaseDispatch(ctx, f.tenant, f.actor, &draft.Dispatch.ID, "prepare", raw, allowLocation)
	requireConflict(t, err)
	requireQuantities(t, f.balancedStock(t), 10, 10, 0)
}
