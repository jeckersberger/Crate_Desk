package rental

import (
	"github.com/google/uuid"
	"time"
)

const (
	ReconcileStock  = "reconcile_stock"
	ReleaseRepaired = "release_repaired"
)

type StockCommand struct {
	SourceLocationID  *uuid.UUID `json:"source_location_id,omitempty"`
	OperationID       uuid.UUID  `json:"operation_id"`
	Action            string     `json:"action"`
	ExpectedRevision  *int64     `json:"expected_revision"`
	Reason            string     `json:"reason"`
	QuantityTotal     *int       `json:"quantity_total,omitempty"`
	QuantityAvailable *int       `json:"quantity_available,omitempty"`
	QuantityBlocked   *int       `json:"quantity_blocked,omitempty"`
	Quantity          *int       `json:"quantity,omitempty"`
	Condition         *string    `json:"condition,omitempty"`
	ServiceState      *string    `json:"service_state,omitempty"`
}
type StockConflict struct {
	Code         string     `json:"code"`
	Message      string     `json:"message" translate:"true"`
	AllocationID *uuid.UUID `json:"allocation_id,omitempty"`
	ProjectID    *uuid.UUID `json:"project_id,omitempty"`
	Required     int64      `json:"required"`
	Available    int64      `json:"available"`
}

// StockHold is one active rental hold of the workshop.
type StockHold struct {
	ReferenceID uuid.UUID `json:"reference_id"`
	Source      string    `json:"source"`
	Quantity    int64     `json:"quantity"`
	Reason      string    `json:"reason"`
}

// QuantityHeld is not rentable although it is physically available, on loan or in transit.
type StockSnapshot struct {
	QuantityHeld           int64           `json:"quantity_held"`
	Holds                  []StockHold     `json:"holds,omitempty"`
	QuantityInTransit      int64           `json:"quantity_in_transit"`
	Locations              []LocationStock `json:"locations"`
	UnassignedAvailable    int64           `json:"unassigned_available"`
	UnassignedBlocked      int64           `json:"unassigned_blocked"`
	EquipmentID            uuid.UUID       `json:"equipment_id"`
	StockRevision          int64           `json:"stock_revision"`
	QuantityTotal          int64           `json:"quantity_total"`
	QuantityAvailable      int64           `json:"quantity_available"`
	QuantityBlocked        int64           `json:"quantity_blocked"`
	QuantityOutstanding    int64           `json:"quantity_outstanding"`
	PreparedRemaining      int64           `json:"prepared_remaining"`
	Condition              string          `json:"condition"`
	Status                 string          `json:"status"`
	IsActive               bool            `json:"is_active"`
	ReconciliationRequired bool            `json:"reconciliation_required"`
	Conflicts              []StockConflict `json:"conflicts"`
}
type StockResult struct {
	OperationID uuid.UUID     `json:"operation_id"`
	Action      string        `json:"action"`
	Reason      string        `json:"reason"`
	ActorID     uuid.UUID     `json:"actor_id"`
	AcceptedAt  time.Time     `json:"accepted_at"`
	Before      StockSnapshot `json:"before"`
	After       StockSnapshot `json:"after"`
}
type StockHistoryEntry struct {
	ActorID uuid.UUID   `json:"actor_id"`
	Reason  string      `json:"reason"`
	Result  StockResult `json:"result"`
}
