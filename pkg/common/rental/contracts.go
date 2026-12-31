// Package rental defines the transport contract of inventory's rental core.
// Tenant and actor identifiers always come from verified authentication context.
package rental

import (
	"time"

	"github.com/google/uuid"
)

const (
	Allocate = "allocate"
	Release  = "release"
	Checkout = "checkout"
	Checkin  = "checkin"

	Serviceable = "serviceable"
	Damaged     = "damaged"
)

// Command describes one idempotent operation. Allocate sets the desired total
// project quantity; checkout/checkin move a positive quantity against it.
type Command struct {
	SourceUnassigned bool       `json:"source_unassigned,omitempty"`
	OperationID      uuid.UUID  `json:"operation_id"`
	Action           string     `json:"action"`
	ProjectID        *uuid.UUID `json:"project_id,omitempty"`
	EquipmentID      uuid.UUID  `json:"equipment_id"`
	AllocationID     *uuid.UUID `json:"allocation_id,omitempty"`
	Quantity         int        `json:"quantity"`
	StartsAt         *time.Time `json:"starts_at,omitempty"`
	EndsAt           *time.Time `json:"ends_at,omitempty"`
	LocationID       *uuid.UUID `json:"location_id,omitempty"`
	Disposition      string     `json:"disposition,omitempty"`
	Notes            string     `json:"notes,omitempty"`
}

// Allocation separates the lifetime plan, physical handovers and accepted or
// blocked returns. Outstanding material remains open until actually returned.
// Consumables are settled when they are issued: Returned includes Consumed, the
// part that never came back, so nothing is ever outstanding.
type Allocation struct {
	ID              uuid.UUID  `json:"id"`
	ProjectID       uuid.UUID  `json:"project_id"`
	EquipmentID     uuid.UUID  `json:"equipment_id"`
	RequirementID   *uuid.UUID `json:"requirement_id,omitempty"`
	SourceKind      string     `json:"source_kind,omitempty"`
	Quantity        int        `json:"quantity"`
	CheckedOut      int        `json:"checked_out"`
	Returned        int        `json:"returned"`
	ReturnedDamaged int        `json:"returned_damaged"`
	Outstanding     int        `json:"outstanding"`
	Consumed        int        `json:"consumed,omitempty"`
	StartsAt        *time.Time `json:"starts_at,omitempty"`
	EndsAt          *time.Time `json:"ends_at,omitempty"`
	Status          string     `json:"status"`
	Notes           string     `json:"notes,omitempty"`
}

// Result is persisted with the operation so a retry recovers the same outcome.
type Result struct {
	FromLocationID    *uuid.UUID `json:"from_location_id"`
	ToLocationID      *uuid.UUID `json:"to_location_id"`
	StockRevision     int64      `json:"stock_revision"`
	OperationID       uuid.UUID  `json:"operation_id"`
	Action            string     `json:"action"`
	Allocation        Allocation `json:"allocation"`
	QuantityAvailable int        `json:"quantity_available"`
	QuantityBlocked   int        `json:"quantity_blocked"`
	AcceptedAt        time.Time  `json:"accepted_at"`
}
