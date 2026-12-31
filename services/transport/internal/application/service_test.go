package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

var (
	trTenantID = uuid.New()
	trActor    = domain.Actor{ID: uuid.New(), Email: "dispo@example.test", Role: domain.RoleManager}
	trCtx      = context.Background()
	trStart    = time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	trEnd      = trStart.Add(4 * time.Hour)
)

type orderFixture struct {
	orders   *mockOrderRepo
	vehicles *mockVehicleRepo
	items    *mockItemRepo
	events   *mockEventRepo
	proofs   *mockProofRepo
	service  *OrderService
	stored   *domain.TransportOrder
}

// newOrderFixture keeps one order in memory, so reads reflect earlier writes.
func newOrderFixture(status string) *orderFixture {
	vehicleID := uuid.New()
	f := &orderFixture{
		orders: &mockOrderRepo{}, vehicles: &mockVehicleRepo{}, items: &mockItemRepo{}, events: &mockEventRepo{}, proofs: &mockProofRepo{},
		stored: &domain.TransportOrder{
			ID: uuid.New(), TenantID: trTenantID, Type: domain.OrderTypeDelivery, Status: status,
			VehicleID: &vehicleID, ScheduledAt: &trStart, ArrivalAt: &trEnd,
		},
	}
	f.orders.getByIDFn = func(context.Context, uuid.UUID, uuid.UUID) (*domain.TransportOrder, error) {
		order := *f.stored
		return &order, nil
	}
	save := func(_ context.Context, o *domain.TransportOrder) error { f.stored = o; return nil }
	f.orders.createFn, f.orders.updateFn = save, save
	f.vehicles.getByIDFn = func(_ context.Context, id, tenantID uuid.UUID) (*domain.Vehicle, error) {
		return &domain.Vehicle{ID: id, TenantID: tenantID, Name: "Sprinter", PayloadKg: 1000, VolumeM3: 10, IsActive: true}, nil
	}
	f.service = NewOrderService(OrderRepositories{
		Orders: f.orders, Items: f.items, Costs: &mockCostRepo{}, Events: f.events, Proofs: f.proofs, Vehicles: f.vehicles, Tx: mockTx{},
	}, zerolog.Nop())
	return f
}

func (f *orderFixture) status(target string) error {
	_, err := f.service.ChangeStatus(trCtx, f.stored.ID, trTenantID, trActor, StatusInput{Status: target})
	return err
}

func wantError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("expected %v, got %v", want, err)
	}
}

func TestVehicleService_Create(t *testing.T) {
	var stored *domain.Vehicle
	repo := &mockVehicleRepo{
		createFn:  func(_ context.Context, v *domain.Vehicle) error { stored = v; return nil },
		getByIDFn: func(context.Context, uuid.UUID, uuid.UUID) (*domain.Vehicle, error) { return stored, nil },
	}
	svc := NewVehicleService(repo, &mockOrderRepo{}, mockTx{}, zerolog.Nop())
	v, err := svc.Create(trCtx, trTenantID, VehicleInput{Name: " Sprinter "})
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "Sprinter" || v.Type != domain.VehicleTypeVan || v.FuelType != "diesel" || v.Status != domain.VehicleAvailable {
		t.Fatalf("unexpected defaults: %+v", v)
	}
	negative, badDate := -1, "31.12.2026"
	for name, tt := range map[string]struct {
		in   VehicleInput
		want error
	}{
		"name":    {VehicleInput{Name: " "}, domain.ErrMissingVehicleName},
		"type":    {VehicleInput{Name: "A", Type: "lkw"}, domain.ErrInvalidVehicleType},
		"license": {VehicleInput{Name: "A", LicenseClass: "X"}, domain.ErrInvalidLicenseClass},
		"payload": {VehicleInput{Name: "A", PayloadKg: &negative}, domain.ErrInvalidVehicleValue},
		"date":    {VehicleInput{Name: "A", HUDueDate: &badDate}, domain.ErrInvalidDate},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Create(trCtx, trTenantID, tt.in)
			wantError(t, err, tt.want)
		})
	}
}

func TestOrderService_Create(t *testing.T) {
	f := newOrderFixture(domain.StatusPlanned)
	in := OrderInput{VehicleID: f.stored.VehicleID, ScheduledAt: &trStart, ArrivalAt: &trEnd}
	o, err := f.service.Create(trCtx, trTenantID, trActor, "", in)
	if err != nil {
		t.Fatal(err)
	}
	if o.Type != domain.OrderTypeDelivery || o.Status != domain.StatusPlanned {
		t.Fatalf("unexpected defaults: %+v", o)
	}
	if len(f.events.events) != 1 || f.events.events[0].Kind != domain.EventCreated || f.events.events[0].ActorEmail != trActor.Email {
		t.Fatalf("creation must be logged: %+v", f.events.events)
	}

	_, err = f.service.Create(trCtx, trTenantID, trActor, "", OrderInput{ScheduledAt: &trEnd, ArrivalAt: &trStart})
	wantError(t, err, domain.ErrInvalidPeriod)
	_, err = f.service.Create(trCtx, trTenantID, trActor, "", OrderInput{ScheduledAt: &trStart})
	wantError(t, err, domain.ErrInvalidPeriod)
	_, err = f.service.Create(trCtx, trTenantID, trActor, "", OrderInput{Type: "invalid", ScheduledAt: &trStart, ArrivalAt: &trEnd})
	wantError(t, err, domain.ErrInvalidOrderType)

	f.orders.booked = true
	_, err = f.service.Create(trCtx, trTenantID, trActor, "", in)
	wantError(t, err, domain.ErrVehicleBooked)

	f.vehicles.getByIDFn = func(context.Context, uuid.UUID, uuid.UUID) (*domain.Vehicle, error) {
		return &domain.Vehicle{IsActive: false}, nil
	}
	_, err = f.service.Create(trCtx, trTenantID, trActor, "", in)
	wantError(t, err, domain.ErrVehicleRetired)
}

func TestOrderService_WorkflowIsLogged(t *testing.T) {
	f := newOrderFixture(domain.StatusPlanned)
	start, end := 1000, 1120
	steps := []StatusInput{
		{Status: domain.StatusLoading}, {Status: domain.StatusInTransit, KmStart: &start},
		{Status: domain.StatusDelivered, Note: "Rampe 3"}, {Status: domain.StatusCompleted, KmEnd: &end},
	}
	for _, step := range steps {
		if _, err := f.service.ChangeStatus(trCtx, f.stored.ID, trTenantID, trActor, step); err != nil {
			t.Fatalf("%s: %v", step.Status, err)
		}
	}
	if f.stored.CompletedAt == nil || *f.stored.KmStart != start || *f.stored.KmEnd != end {
		t.Fatalf("result not stored: %+v", f.stored)
	}
	if len(f.events.events) != 4 || f.events.events[2].Note != "Rampe 3" || f.events.events[2].FromStatus != domain.StatusInTransit {
		t.Fatalf("log incomplete: %+v", f.events.events)
	}
	wantError(t, f.status(domain.StatusCompleted), domain.ErrOrderAlreadyCompleted)
}

func TestOrderService_DepartureChecksVehicleAndWeight(t *testing.T) {
	f := newOrderFixture(domain.StatusLoading)
	heavy := 600.0
	f.items.listByOrderFn = func(context.Context, uuid.UUID, uuid.UUID) ([]*domain.TransportItem, error) {
		return []*domain.TransportItem{{Quantity: 2, WeightKg: &heavy}}, nil
	}
	wantError(t, f.status(domain.StatusInTransit), domain.ErrOverweight)
	if f.stored.Status != domain.StatusLoading || len(f.events.events) != 0 {
		t.Fatal("rejected departure must not change or log anything")
	}

	f = newOrderFixture(domain.StatusPlanned)
	f.orders.count = 1
	wantError(t, f.status(domain.StatusLoading), domain.ErrVehicleInUse)
	f.vehicles.getByIDFn = func(context.Context, uuid.UUID, uuid.UUID) (*domain.Vehicle, error) {
		return &domain.Vehicle{IsActive: true, InMaintenance: true}, nil
	}
	wantError(t, f.status(domain.StatusLoading), domain.ErrVehicleInMaintenance)
}

func TestOrderService_LockedAfterDeparture(t *testing.T) {
	f := newOrderFixture(domain.StatusInTransit)
	_, err := f.service.Update(trCtx, f.stored.ID, trTenantID, "", OrderInput{ScheduledAt: &trStart, ArrivalAt: &trEnd})
	wantError(t, err, domain.ErrOrderLocked)
	_, err = f.service.AddItem(trCtx, f.stored.ID, trTenantID, ItemInput{EquipmentID: uuid.New()})
	wantError(t, err, domain.ErrOrderLocked)
	wantError(t, f.service.RemoveItem(trCtx, f.stored.ID, uuid.New(), trTenantID), domain.ErrOrderLocked)
}

func TestOrderService_Items(t *testing.T) {
	f := newOrderFixture(domain.StatusPlanned)
	_, err := f.service.AddItem(trCtx, f.stored.ID, trTenantID, ItemInput{})
	wantError(t, err, domain.ErrMissingEquipmentID)
	item, err := f.service.AddItem(trCtx, f.stored.ID, trTenantID, ItemInput{EquipmentID: uuid.New()})
	if err != nil || item.Quantity != 1 || item.WeightKg != nil {
		t.Fatalf("default quantity 1 and unknown weight expected: %+v %v", item, err)
	}
	f.items.listByOrderFn = func(context.Context, uuid.UUID, uuid.UUID) ([]*domain.TransportItem, error) {
		return []*domain.TransportItem{item}, nil
	}
	_, err = f.service.AddItem(trCtx, f.stored.ID, trTenantID, ItemInput{EquipmentID: item.EquipmentID})
	wantError(t, err, domain.ErrDuplicateItem)
	_, err = f.service.UpdateItem(trCtx, f.stored.ID, item.ID, trTenantID, ItemInput{Quantity: 0})
	wantError(t, err, domain.ErrInvalidItem)
	_, err = f.service.UpdateItem(trCtx, f.stored.ID, uuid.New(), trTenantID, ItemInput{Quantity: 1})
	wantError(t, err, domain.ErrItemNotFound)
}

func TestOrderService_CostsAndNotes(t *testing.T) {
	f := newOrderFixture(domain.StatusCompleted)
	_, err := f.service.AddCost(trCtx, f.stored.ID, trTenantID, CostInput{AmountCents: 100})
	wantError(t, err, domain.ErrCostTypeRequired)
	_, err = f.service.AddCost(trCtx, f.stored.ID, trTenantID, CostInput{CostType: "fuel"})
	wantError(t, err, domain.ErrInvalidAmount)
	wantError(t, f.service.AddNote(trCtx, f.stored.ID, trTenantID, trActor, NoteInput{Note: "  "}), domain.ErrInvalidNote)
}

func TestOrderService_CapacityCheck_NoVehicle(t *testing.T) {
	f := newOrderFixture(domain.StatusPlanned)
	f.stored.VehicleID = nil
	_, err := f.service.CapacityCheck(trCtx, f.stored.ID, trTenantID)
	wantError(t, err, domain.ErrNoVehicleAssigned)
}
