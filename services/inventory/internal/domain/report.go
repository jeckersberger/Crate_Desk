package domain

import (
	"time"

	"github.com/google/uuid"
)

// EquipmentUsage sums up how much a device was rented in a period. One unit out
// for one calendar day is one rental day.
type EquipmentUsage struct {
	EquipmentID    uuid.UUID `json:"equipment_id"`
	Name           string    `json:"name"`
	LoanPartner    string    `json:"loan_partner,omitempty"` // owner of a borrowed device
	IsActive       bool      `json:"is_active"`
	QuantityTotal  int64     `json:"quantity_total"`
	RentalPriceDay int64     `json:"rental_price_day"` // cents per unit
	PurchasePrice  int64     `json:"purchase_price"`   // cents per unit
	RentalDays     int64     `json:"rental_days"`
	// PossibleDays is the stock multiplied by the days since the period began or
	// the device was created, up to today.
	PossibleDays int64 `json:"possible_days"`
	Projects     int64 `json:"projects"`
	Damaged      int64 `json:"damaged"` // units reported as damaged in the period
}

// OutstandingRental is issued material whose planned end has passed or is unknown.
type OutstandingRental struct {
	EquipmentID   uuid.UUID  `json:"equipment_id"`
	EquipmentName string     `json:"equipment_name"`
	ProjectID     uuid.UUID  `json:"project_id"`
	Quantity      int64      `json:"quantity"`
	EndsAt        *time.Time `json:"ends_at"` // exclusive
}
