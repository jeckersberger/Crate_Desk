package domain

import (
	"time"

	"github.com/google/uuid"
)

const (
	OrderTypeDelivery = "delivery"
	OrderTypePickup   = "pickup"
	OrderTypeTransfer = "transfer"
)

var validOrderTypes = map[string]bool{
	OrderTypeDelivery: true, OrderTypePickup: true, OrderTypeTransfer: true,
}

// ValidOrderType checks whether the given string is a valid order type.
func ValidOrderType(t string) bool { return validOrderTypes[t] }

const (
	StatusPlanned   = "planned"
	StatusLoading   = "loading"
	StatusInTransit = "in_transit"
	StatusDelivered = "delivered"
	StatusCompleted = "completed"
	StatusCancelled = "cancelled"
)

// statusTransitions is the only place that defines the tour workflow.
var statusTransitions = map[string][]string{
	StatusPlanned:   {StatusLoading, StatusCancelled},
	StatusLoading:   {StatusInTransit, StatusPlanned, StatusCancelled},
	StatusInTransit: {StatusDelivered},
	StatusDelivered: {StatusCompleted},
	StatusCompleted: {},
	StatusCancelled: {},
}

// OpenStatuses are all statuses that still reserve the vehicle.
var OpenStatuses = []string{StatusPlanned, StatusLoading, StatusInTransit, StatusDelivered}

// RunningStatuses are all statuses in which the vehicle is physically occupied.
var RunningStatuses = []string{StatusLoading, StatusInTransit, StatusDelivered}

// ValidStatus checks whether the given string is a valid order status.
func ValidStatus(s string) bool {
	_, ok := statusTransitions[s]
	return ok
}

// TransportOrder represents a tour: equipment transport with vehicle and driver.
type TransportOrder struct {
	ID        uuid.UUID  `json:"id"`
	TenantID  uuid.UUID  `json:"tenant_id"`
	ProjectID *uuid.UUID `json:"project_id"`
	VehicleID *uuid.UUID `json:"vehicle_id"`
	DriverID  *uuid.UUID `json:"driver_id"` // crew member of the crew service
	// DriverUserID is the driver's account, looked up when the tour was saved.
	DriverUserID    *uuid.UUID `json:"driver_user_id"`
	Type            string     `json:"type"`
	Status          string     `json:"status"`
	PickupAddress   string     `json:"pickup_address,omitempty"`
	DeliveryAddress string     `json:"delivery_address,omitempty"`
	ScheduledAt     *time.Time `json:"scheduled_at"` // planned departure
	ArrivalAt       *time.Time `json:"arrival_at"`   // planned arrival, end of the vehicle booking
	KmStart         *int       `json:"km_start"`
	KmEnd           *int       `json:"km_end"`
	CompletedAt     *time.Time `json:"completed_at"`
	Pricing
	Notes     string     `json:"notes,omitempty"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`

	// Read-only totals calculated by the repository.
	ItemCount        int     `json:"item_count"`
	LoadedWeightKg   float64 `json:"loaded_weight_kg"`
	LoadedVolumeM3   float64 `json:"loaded_volume_m3"`
	TotalCostCents   int64   `json:"total_cost_cents"`
	HasDeliveryProof bool    `json:"has_delivery_proof"`
}

// Validate checks the planning data of a tour.
func (o *TransportOrder) Validate() error {
	if !ValidOrderType(o.Type) {
		return ErrInvalidOrderType
	}
	if o.ScheduledAt == nil || o.ArrivalAt == nil || !o.ArrivalAt.After(*o.ScheduledAt) {
		return ErrInvalidPeriod
	}
	if tooLong(o.PickupAddress, o.DeliveryAddress, o.Notes) {
		return ErrTextTooLong
	}
	return o.Normalize()
}

// Editable reports whether planning data and load may still change.
func (o *TransportOrder) Editable() error {
	if o.Status != StatusPlanned && o.Status != StatusLoading {
		return ErrOrderLocked
	}
	return nil
}

// Transition moves the tour to the target status if the workflow allows it.
func (o *TransportOrder) Transition(target string, now time.Time) error {
	if !ValidStatus(target) {
		return ErrInvalidStatus
	}
	if o.Status == StatusCompleted {
		return ErrOrderAlreadyCompleted
	}
	allowed := false
	for _, next := range statusTransitions[o.Status] {
		allowed = allowed || next == target
	}
	if !allowed {
		return ErrInvalidTransition
	}
	if target != StatusPlanned && target != StatusCancelled && o.VehicleID == nil {
		return ErrNoVehicleAssigned
	}
	o.Status = target
	if target == StatusCompleted {
		o.CompletedAt = &now
	}
	return nil
}

// SetMileage records odometer readings; nil keeps the stored value.
func (o *TransportOrder) SetMileage(start, end *int) error {
	if start == nil && end == nil {
		return nil
	}
	arrived := o.Status == StatusDelivered || o.Status == StatusCompleted
	if (start != nil && !arrived && o.Status != StatusInTransit) || (end != nil && !arrived) {
		return ErrMileageNotAllowed
	}
	if start == nil {
		start = o.KmStart
	}
	if end == nil {
		end = o.KmEnd
	}
	if start == nil || !within(start, 9999999) || !within(end, 9999999) || (end != nil && *end < *start) {
		return ErrInvalidMileage
	}
	o.KmStart, o.KmEnd = start, end
	return nil
}
