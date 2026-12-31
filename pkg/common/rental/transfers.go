package rental

import (
	"github.com/google/uuid"
	"time"
)

const TransferMaxLines = 200

type TransferPlanLine struct {
	EquipmentID    uuid.UUID `json:"equipment_id"`
	FromLocationID uuid.UUID `json:"from_location_id"`
	ToLocationID   uuid.UUID `json:"to_location_id"`
	StockClass     string    `json:"stock_class"`
	Quantity       int64     `json:"quantity"`
}
type TransferCreate struct {
	OperationID uuid.UUID          `json:"operation_id"`
	Notes       string             `json:"notes,omitempty"`
	Items       []TransferPlanLine `json:"items"`
}
type TransferStockRevision struct {
	EquipmentID      uuid.UUID `json:"equipment_id"`
	ExpectedRevision int64     `json:"expected_revision"`
}
type TransferReceiptLine struct {
	LineID            uuid.UUID `json:"line_id"`
	QuantityAvailable *int64    `json:"quantity_available,omitempty"`
	QuantityBlocked   *int64    `json:"quantity_blocked,omitempty"`
	Quantity          *int64    `json:"quantity,omitempty"`
}

// dispatch: all lines, no items; receive/return_to_source: items with both
// quantity_available and quantity_blocked; resolve_loss: items with quantity.
// cancel is permitted only before dispatch. Every command requires reason.
// Physical actions require current stock revisions for exactly affected equipment.
type TransferCommand struct {
	OperationID            uuid.UUID               `json:"operation_id"`
	Action                 string                  `json:"action"`
	ExpectedRevision       *int64                  `json:"expected_revision"`
	Reason                 string                  `json:"reason"`
	ExpectedStockRevisions []TransferStockRevision `json:"expected_stock_revisions,omitempty"`
	Items                  []TransferReceiptLine   `json:"items,omitempty"`
}
type TransferHeader struct {
	ID           uuid.UUID  `json:"id"`
	TenantID     uuid.UUID  `json:"tenant_id"`
	Status       string     `json:"status"`
	Revision     int64      `json:"revision"`
	LineCount    int        `json:"line_count"`
	CreatedBy    uuid.UUID  `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
	DispatchedBy *uuid.UUID `json:"dispatched_by"`
	DispatchedAt *time.Time `json:"dispatched_at"`
	CompletedBy  *uuid.UUID `json:"completed_by"`
	CompletedAt  *time.Time `json:"completed_at"`
	Notes        string     `json:"notes"`
}
type TransferLine struct {
	ID uuid.UUID `json:"id"`
	TransferPlanLine
	EquipmentName      string `json:"equipment_name"`
	Barcode            string `json:"barcode"`
	QuantityDispatched int64  `json:"quantity_dispatched"`
	ReceivedAvailable  int64  `json:"received_available"`
	ReceivedBlocked    int64  `json:"received_blocked"`
	ReturnedAvailable  int64  `json:"returned_available"`
	ReturnedBlocked    int64  `json:"returned_blocked"`
	QuantityLost       int64  `json:"quantity_lost"`
	QuantityInTransit  int64  `json:"quantity_in_transit"`
}
type TransferEquipment struct {
	EquipmentID uuid.UUID     `json:"equipment_id"`
	Stock       StockSnapshot `json:"stock"`
}
type TransferDetail struct {
	Transfer    TransferHeader      `json:"transfer"`
	Lines       []TransferLine      `json:"lines"`
	Equipment   []TransferEquipment `json:"equipment"`
	LastReceipt *TransferResult     `json:"last_receipt"`
}
type TransferResult struct {
	OperationID uuid.UUID          `json:"operation_id"`
	Action      string             `json:"action"`
	TransferID  uuid.UUID          `json:"transfer_id"`
	ActorID     uuid.UUID          `json:"actor_id"`
	AcceptedAt  time.Time          `json:"accepted_at"`
	Reason      string             `json:"reason"`
	Transfer    TransferHeader     `json:"transfer"`
	Lines       []TransferLine     `json:"lines"`
	Changes     []CountStockChange `json:"changes"`
}
