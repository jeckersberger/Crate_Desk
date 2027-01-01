package domain

import (
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"time"
)

// Calendar requests use inclusive UTC dates. Responses expose the resulting
// half-open interval; all quantities project current stock and commitments.
const AvailabilityProvenance = "rental_allocations_and_current_stock"
const AvailabilityMaxDays = 366
const AvailabilityMaxBatch = 100

type AvailabilityInterval struct {
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	Reserved  int64     `json:"reserved"`
	Available int64     `json:"available"`
}
type AvailabilityBooking struct {
	AllocationID        uuid.UUID  `json:"allocation_id"`
	ProjectID           uuid.UUID  `json:"project_id"`
	EquipmentID         uuid.UUID  `json:"equipment_id"`
	Status              string     `json:"status"`
	Quantity            int64      `json:"quantity"`
	QuantityOutstanding int64      `json:"quantity_outstanding"`
	StartsAt            *time.Time `json:"starts_at"`
	EndsAt              *time.Time `json:"ends_at"`
	EffectiveStart      *time.Time `json:"effective_start"`
	EffectiveEnd        *time.Time `json:"effective_end"`
	Overdue             bool       `json:"overdue"`
	SourceKind          string     `json:"source_kind"`
}

// AvailabilityTurnaround is returned material that is still being prepared.
type AvailabilityTurnaround struct {
	Quantity      int64     `json:"quantity"`
	ReturnedAt    time.Time `json:"returned_at"`
	AvailableFrom time.Time `json:"available_from"`
}

// EquipmentWindow asks for one device over one period.
type EquipmentWindow struct {
	EquipmentID uuid.UUID
	From, To    time.Time
}

type EquipmentAvailability struct {
	EquipmentID            uuid.UUID                `json:"equipment_id"`
	EquipmentName          string                   `json:"equipment_name"`
	From                   time.Time                `json:"from"`
	To                     time.Time                `json:"to"`
	AsOf                   time.Time                `json:"as_of"`
	StockRevision          int64                    `json:"stock_revision"`
	TotalQty               int64                    `json:"total_qty"`
	Capacity               int64                    `json:"capacity"`
	Available              int64                    `json:"available"`
	Reserved               int64                    `json:"reserved"`
	Blocked                int64                    `json:"blocked"`
	Held                   int64                    `json:"held"`
	Holds                  []rental.StockHold       `json:"holds"`
	InMaintenance          int64                    `json:"in_maintenance"`
	InTransit              int64                    `json:"in_transit"`
	PreparedRemaining      int64                    `json:"prepared_remaining"`
	QuantityOutstanding    int64                    `json:"quantity_outstanding"`
	IsActive               bool                     `json:"is_active"`
	Condition              string                   `json:"condition"`
	Status                 string                   `json:"status"`
	ReconciliationRequired bool                     `json:"reconciliation_required"`
	Provenance             string                   `json:"provenance"`
	Bookings               []AvailabilityBooking    `json:"bookings"`
	BufferHours            int                      `json:"buffer_hours"`
	Turnarounds            []AvailabilityTurnaround `json:"turnarounds"`
	Intervals              []AvailabilityInterval   `json:"intervals"`
	// Loan is set for devices of a partner; outside its period nothing is free.
	Loan *EquipmentLoan `json:"loan,omitempty"`
}
