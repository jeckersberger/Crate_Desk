package domain

import (
	"time"

	"github.com/google/uuid"
)

// TransportItem is one loaded equipment position. Weight and volume are per
// piece; nil means unknown, which is reported separately from zero.
type TransportItem struct {
	ID            uuid.UUID `json:"id"`
	TenantID      uuid.UUID `json:"tenant_id"`
	OrderID       uuid.UUID `json:"order_id"`
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name"`
	Quantity      int       `json:"quantity"`
	WeightKg      *float64  `json:"weight_kg"`
	VolumeM3      *float64  `json:"volume_m3"`
	Notes         string    `json:"notes,omitempty"`
}

// Validate checks quantity and optional measurements.
func (i *TransportItem) Validate() error {
	if i.EquipmentID == uuid.Nil {
		return ErrMissingEquipmentID
	}
	if i.Quantity < 1 || i.Quantity > 100000 || !measureValid(i.WeightKg) || !measureValid(i.VolumeM3) {
		return ErrInvalidItem
	}
	if tooLong(i.Notes, i.EquipmentName) {
		return ErrTextTooLong
	}
	return nil
}

func measureValid(value *float64) bool {
	return value == nil || (*value >= 0 && *value <= 100000)
}

// Cost types a tour can cause.
var validCostTypes = map[string]bool{
	"fuel": true, "toll": true, "parking": true, "rental": true, "driver": true, "other": true,
}

// TransportCost represents a cost entry associated with a transport order.
type TransportCost struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	OrderID     uuid.UUID `json:"order_id"`
	CostType    string    `json:"cost_type"`
	AmountCents int64     `json:"amount_cents"`
	Notes       string    `json:"notes,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Validate checks cost type and amount.
func (c *TransportCost) Validate() error {
	if !validCostTypes[c.CostType] {
		return ErrCostTypeRequired
	}
	if c.AmountCents <= 0 || c.AmountCents > 1_000_000_000 {
		return ErrInvalidAmount
	}
	if tooLong(c.Notes) {
		return ErrTextTooLong
	}
	return nil
}

// Event kinds of the tour log.
const (
	EventCreated = "created"
	EventStatus  = "status"
	EventMileage = "mileage"
	EventNote    = "note"
	EventProof   = "proof"
)

// OrderEvent is one immutable entry of the tour log.
type OrderEvent struct {
	ID         uuid.UUID `json:"id"`
	TenantID   uuid.UUID `json:"tenant_id"`
	OrderID    uuid.UUID `json:"order_id"`
	Kind       string    `json:"kind"`
	FromStatus string    `json:"from_status,omitempty"`
	ToStatus   string    `json:"to_status,omitempty"`
	Note       string    `json:"note,omitempty"`
	ActorID    uuid.UUID `json:"actor_id"`
	ActorEmail string    `json:"actor_email"`
	CreatedAt  time.Time `json:"created_at"`
}

// CapacityCheckResult holds the result of a vehicle capacity check for a transport order.
// PayloadKg or VolumeM3 of 0 means the vehicle has no such limit on record.
type CapacityCheckResult struct {
	VehicleID          uuid.UUID `json:"vehicle_id"`
	VehicleName        string    `json:"vehicle_name"`
	PayloadKg          int       `json:"payload_kg"`
	VolumeM3           float64   `json:"volume_m3"`
	UsedKg             float64   `json:"used_kg"`
	UsedM3             float64   `json:"used_m3"`
	FitsWeight         bool      `json:"fits_weight"`
	FitsVolume         bool      `json:"fits_volume"`
	ItemsWithoutWeight int       `json:"items_without_weight"`
	ItemsWithoutVolume int       `json:"items_without_volume"`
}

// CheckCapacity sums the load and compares it with the vehicle limits.
func CheckCapacity(vehicle *Vehicle, items []*TransportItem) *CapacityCheckResult {
	result := &CapacityCheckResult{
		VehicleID: vehicle.ID, VehicleName: vehicle.Name,
		PayloadKg: vehicle.PayloadKg, VolumeM3: vehicle.VolumeM3,
	}
	for _, item := range items {
		if item.WeightKg == nil {
			result.ItemsWithoutWeight++
		} else {
			result.UsedKg += *item.WeightKg * float64(item.Quantity)
		}
		if item.VolumeM3 == nil {
			result.ItemsWithoutVolume++
		} else {
			result.UsedM3 += *item.VolumeM3 * float64(item.Quantity)
		}
	}
	result.UsedKg, result.UsedM3 = round3(result.UsedKg), round3(result.UsedM3)
	result.FitsWeight = vehicle.PayloadKg == 0 || result.UsedKg <= float64(vehicle.PayloadKg)
	result.FitsVolume = vehicle.VolumeM3 == 0 || result.UsedM3 <= vehicle.VolumeM3
	return result
}

// OrderSummary aggregates the tours of a tenant; km and cost refer to tours
// completed within the requested period.
type OrderSummary struct {
	OpenOrders      int64 `json:"open_orders"`
	CompletedOrders int64 `json:"completed_orders"`
	KmDriven        int64 `json:"km_driven"`
	CostCents       int64 `json:"cost_cents"`
}
