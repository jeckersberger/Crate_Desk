package rental

import (
	"github.com/google/uuid"
	"time"
)

const MoveStock = "move_stock"

type LocationStock struct {
	LocationID        uuid.UUID `json:"location_id"`
	QuantityAvailable int64     `json:"quantity_available"`
	QuantityBlocked   int64     `json:"quantity_blocked"`
}

// Null selectors explicitly identify the unassigned residual bucket. HTTP
// decoding requires both keys, so omission can never silently select a bucket.
type LocationCommand struct {
	OperationID      uuid.UUID  `json:"operation_id"`
	Action           string     `json:"action"`
	ExpectedRevision *int64     `json:"expected_revision"`
	FromLocationID   *uuid.UUID `json:"from_location_id"`
	ToLocationID     *uuid.UUID `json:"to_location_id"`
	Quantity         int        `json:"quantity"`
	StockClass       string     `json:"stock_class"`
	Reason           string     `json:"reason"`
}

type LocationResult struct {
	OperationID    uuid.UUID     `json:"operation_id"`
	Action         string        `json:"action"`
	EquipmentID    uuid.UUID     `json:"equipment_id"`
	ActorID        uuid.UUID     `json:"actor_id"`
	AcceptedAt     time.Time     `json:"accepted_at"`
	Reason         string        `json:"reason"`
	StockClass     string        `json:"stock_class"`
	Quantity       int           `json:"quantity"`
	FromLocationID *uuid.UUID    `json:"from_location_id"`
	ToLocationID   *uuid.UUID    `json:"to_location_id"`
	Before         StockSnapshot `json:"before"`
	After          StockSnapshot `json:"after"`
}
