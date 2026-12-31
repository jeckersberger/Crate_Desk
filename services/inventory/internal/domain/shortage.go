package domain

import (
	"time"

	"github.com/google/uuid"
)

// EquipmentShortage is equipment whose confirmed bookings and open demand exceed
// the rentable stock at some point of the requested range.
type EquipmentShortage struct {
	EquipmentID   uuid.UUID         `json:"equipment_id"`
	EquipmentName string            `json:"equipment_name"`
	LoanPartner   string            `json:"loan_partner,omitempty"` // owner of a borrowed device
	Capacity      int64             `json:"capacity"`
	Required      int64             `json:"required"`
	Missing       int64             `json:"missing"`
	From          time.Time         `json:"from"`
	To            time.Time         `json:"to"`
	Projects      []ShortageProject `json:"projects"`
}

// ShortageProject is one project's demand during the shortage. Open quantities
// are requested but not backed by stock.
type ShortageProject struct {
	ProjectID uuid.UUID `json:"project_id"`
	Confirmed int64     `json:"confirmed"`
	Open      int64     `json:"open"`
}
