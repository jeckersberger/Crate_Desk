package domain

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidOrderType(t *testing.T) {
	valid := []string{OrderTypeDelivery, OrderTypePickup, OrderTypeTransfer}
	for _, v := range valid {
		if !ValidOrderType(v) {
			t.Errorf("ValidOrderType(%q) = false, want true", v)
		}
	}
	invalid := []string{"", "unknown", "DELIVERY", "move"}
	for _, v := range invalid {
		if ValidOrderType(v) {
			t.Errorf("ValidOrderType(%q) = true, want false", v)
		}
	}
}

func TestValidStatus(t *testing.T) {
	valid := []string{StatusPlanned, StatusLoading, StatusInTransit, StatusDelivered, StatusCompleted, StatusCancelled}
	for _, v := range valid {
		if !ValidStatus(v) {
			t.Errorf("ValidStatus(%q) = false, want true", v)
		}
	}
	invalid := []string{"", "active", "IN_TRANSIT", "done"}
	for _, v := range invalid {
		if ValidStatus(v) {
			t.Errorf("ValidStatus(%q) = true, want false", v)
		}
	}
}

func TestVehicleTypeConstants(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"Van", VehicleTypeVan, "van"},
		{"Truck", VehicleTypeTruck, "truck"},
		{"Trailer", VehicleTypeTrailer, "trailer"},
		{"Car", VehicleTypeCar, "car"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
			}
		})
	}
}

func TestCheckCapacityReportsUnknownMeasurementsAndOverload(t *testing.T) {
	weight, volume := 0.35, 0.1
	vehicle := &Vehicle{PayloadKg: 10, VolumeM3: 0.5}
	result := CheckCapacity(vehicle, []*TransportItem{
		{Quantity: 3, WeightKg: &weight, VolumeM3: &volume}, {Quantity: 2},
	})
	if result.UsedKg != 1.05 || result.UsedM3 != 0.3 || !result.FitsWeight || !result.FitsVolume {
		t.Fatalf("unexpected load: %+v", result)
	}
	if result.ItemsWithoutWeight != 1 || result.ItemsWithoutVolume != 1 {
		t.Fatalf("unknown measurements must be reported: %+v", result)
	}
	heavy := 5.5
	if CheckCapacity(vehicle, []*TransportItem{{Quantity: 2, WeightKg: &heavy}}).FitsWeight {
		t.Fatal("11 kg must not fit into 10 kg payload")
	}
	if !CheckCapacity(&Vehicle{}, []*TransportItem{{Quantity: 2, WeightKg: &heavy}}).FitsWeight {
		t.Fatal("a vehicle without recorded payload has no limit to compare")
	}
}

func TestTransitionWorkflow(t *testing.T) {
	vehicle := uuid.New()
	allowed := map[string][]string{
		StatusPlanned: {StatusLoading, StatusCancelled}, StatusLoading: {StatusPlanned, StatusInTransit, StatusCancelled},
		StatusInTransit: {StatusDelivered}, StatusDelivered: {StatusCompleted}, StatusCompleted: nil, StatusCancelled: nil,
	}
	for from, targets := range allowed {
		for target := range allowed {
			order := &TransportOrder{Status: from, VehicleID: &vehicle}
			err := order.Transition(target, time.Now())
			if want := slices.Contains(targets, target); (err == nil) != want {
				t.Errorf("%s -> %s: err=%v, allowed=%v", from, target, err, want)
			}
			if err != nil && order.Status != from {
				t.Errorf("%s -> %s changed the status despite the error", from, target)
			}
		}
	}
	order := &TransportOrder{Status: StatusPlanned}
	if err := order.Transition(StatusLoading, time.Now()); !errors.Is(err, ErrNoVehicleAssigned) {
		t.Errorf("loading without vehicle: %v", err)
	}
	if err := order.Transition("garbage", time.Now()); !errors.Is(err, ErrInvalidStatus) {
		t.Errorf("unknown status: %v", err)
	}
}

func TestSetMileage(t *testing.T) {
	n := func(v int) *int { return &v }
	tests := []struct {
		name       string
		status     string
		start, end *int
		want       error
	}{
		{"nothing given", StatusPlanned, nil, nil, nil},
		{"start before departure", StatusLoading, n(1), nil, ErrMileageNotAllowed},
		{"start at departure", StatusInTransit, n(1000), nil, nil},
		{"end while driving", StatusInTransit, n(1000), n(1100), ErrMileageNotAllowed},
		{"both after delivery", StatusDelivered, n(1000), n(1100), nil},
		{"end below start", StatusCompleted, n(1000), n(999), ErrInvalidMileage},
		{"end without start", StatusCompleted, nil, n(999), ErrInvalidMileage},
		{"negative", StatusCompleted, n(-1), n(5), ErrInvalidMileage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := (&TransportOrder{Status: tt.status}).SetMileage(tt.start, tt.end); !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestVehicleChangeStatus(t *testing.T) {
	tests := []struct {
		name    string
		vehicle Vehicle
		target  string
		open    int
		want    error
	}{
		{"to workshop despite planned tours", Vehicle{IsActive: true}, VehicleMaintenance, 2, nil},
		{"retire", Vehicle{IsActive: true, InMaintenance: true}, VehicleRetired, 0, nil},
		{"retire with planned tours", Vehicle{IsActive: true}, VehicleRetired, 1, ErrVehicleHasOpenTours},
		{"on tour", Vehicle{IsActive: true, InUse: true}, VehicleMaintenance, 1, ErrVehicleInUse},
		{"reactivate", Vehicle{}, VehicleAvailable, 0, nil},
		{"retired to workshop", Vehicle{}, VehicleMaintenance, 0, ErrVehicleRetired},
		{"unchanged", Vehicle{IsActive: true}, VehicleAvailable, 0, ErrVehicleStatusUnchanged},
		{"in_use is derived", Vehicle{IsActive: true}, VehicleInUse, 0, ErrInvalidVehicleStatus},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.vehicle.ChangeStatus(tt.target, tt.open)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if err == nil && tt.vehicle.Status != tt.target {
				t.Fatalf("status %s, want %s", tt.vehicle.Status, tt.target)
			}
		})
	}
}
