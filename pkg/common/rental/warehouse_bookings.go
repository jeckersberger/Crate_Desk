package rental

import (
	"github.com/google/uuid"
	"time"
)

const (
	ReceiveStock = "receive_stock"
	BlockStock   = "block_stock"
)

// Every JSON key is required, including explicit null for unassigned location.
// Condition describes only the booked quantity; global equipment condition stays unchanged.
type WarehouseCommand struct {
	OperationID      uuid.UUID  `json:"operation_id"`
	Action           string     `json:"action"`
	ExpectedRevision int64      `json:"expected_revision"`
	LocationID       *uuid.UUID `json:"location_id"`
	Quantity         int64      `json:"quantity"`
	Condition        string     `json:"condition"`
	Reason           string     `json:"reason"`
	Reference        string     `json:"reference"`
}
type WarehouseReceipt struct {
	OperationID  uuid.UUID     `json:"operation_id"`
	TenantID     uuid.UUID     `json:"tenant_id"`
	EquipmentID  uuid.UUID     `json:"equipment_id"`
	ActorID      uuid.UUID     `json:"actor_id"`
	Action       string        `json:"action"`
	AcceptedAt   time.Time     `json:"accepted_at"`
	LocationID   *uuid.UUID    `json:"location_id"`
	Quantity     int64         `json:"quantity"`
	Condition    string        `json:"condition"`
	StockClass   string        `json:"stock_class"`
	Reason       string        `json:"reason"`
	Reference    string        `json:"reference"`
	Before       StockSnapshot `json:"before"`
	After        StockSnapshot `json:"after"`
	SHA256       string        `json:"sha256"`
	ManifestJSON string        `json:"manifest_json"`
}
type WarehouseResolve struct {
	Command WarehouseCommand `json:"command"`
}
type WarehouseResolution struct {
	OperationID uuid.UUID         `json:"operation_id"`
	TenantID    uuid.UUID         `json:"tenant_id"`
	EquipmentID uuid.UUID         `json:"equipment_id"`
	ActorID     uuid.UUID         `json:"actor_id"`
	Action      string            `json:"action"`
	Outcome     string            `json:"outcome"`
	ResolvedAt  time.Time         `json:"resolved_at"`
	Command     WarehouseCommand  `json:"command"`
	Receipt     *WarehouseReceipt `json:"receipt"`
}
