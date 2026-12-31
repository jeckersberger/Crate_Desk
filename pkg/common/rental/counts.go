package rental

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"time"
)

// Count scope limits are rejected explicitly, never silently truncated.
const (
	CountMaxEquipment = 500
	CountMaxLocations = 50
	CountMaxLines     = 5000
)

type CountCreate struct {
	OperationID  uuid.UUID    `json:"operation_id"`
	LocationIDs  []*uuid.UUID `json:"location_ids"`
	EquipmentIDs []uuid.UUID  `json:"equipment_ids,omitempty"`
	Notes        string       `json:"notes,omitempty"`
}
type CountCommand struct {
	OperationID       uuid.UUID  `json:"operation_id"`
	Action            string     `json:"action"`
	ExpectedRevision  *int64     `json:"expected_revision"`
	EquipmentID       *uuid.UUID `json:"equipment_id,omitempty"`
	LocationID        *uuid.UUID `json:"location_id,omitempty"`
	MeasuredAvailable *int64     `json:"measured_available,omitempty"`
	MeasuredBlocked   *int64     `json:"measured_blocked,omitempty"`
	Notes             string     `json:"notes,omitempty"`
	Reason            string     `json:"reason,omitempty"`
}

// Actions: measure (requires equipment_id, explicit location_id including null,
// both measured fields); include_equipment/recount_equipment (equipment_id);
// complete/cancel (reason). Recount invalidates all this equipment's measurements.
type CountHeader struct {
	TenantID          uuid.UUID    `json:"tenant_id"`
	ID                uuid.UUID    `json:"id"`
	Status            string       `json:"status"`
	Revision          int64        `json:"revision"`
	LocationIDs       []*uuid.UUID `json:"location_ids"`
	ScopeMode         string       `json:"scope_mode"`
	EquipmentCount    int          `json:"equipment_count"`
	LineCount         int          `json:"line_count"`
	MeasuredLineCount int          `json:"measured_line_count"`
	CreatedBy         uuid.UUID    `json:"created_by"`
	CreatedAt         time.Time    `json:"created_at"`
	CompletedBy       *uuid.UUID   `json:"completed_by"`
	CompletedAt       *time.Time   `json:"completed_at"`
	Notes             string       `json:"notes"`
}
type CountLine struct {
	EquipmentID           uuid.UUID  `json:"equipment_id"`
	LocationID            *uuid.UUID `json:"location_id"`
	ExpectedStockRevision int64      `json:"expected_stock_revision"`
	ExpectedAvailable     int64      `json:"expected_available"`
	ExpectedBlocked       int64      `json:"expected_blocked"`
	MeasuredAvailable     *int64     `json:"measured_available"`
	MeasuredBlocked       *int64     `json:"measured_blocked"`
	RecordedBy            *uuid.UUID `json:"recorded_by"`
	RecordedAt            *time.Time `json:"recorded_at"`
	Notes                 string     `json:"notes"`
}
type CountEquipment struct {
	RFID                 *rfid.Snapshot `json:"rfid,omitempty"`
	CurrentStockRevision int64          `json:"current_stock_revision"`
	Name                 string         `json:"name"`
	Barcode              string         `json:"barcode"`
	EquipmentID          uuid.UUID      `json:"equipment_id"`
	FrozenAt             time.Time      `json:"frozen_at"`
	Baseline             StockSnapshot  `json:"baseline"`
}

type CountResolve struct {
	CountID *uuid.UUID      `json:"count_id"`
	Command json.RawMessage `json:"command"`
}
type CountResolution struct {
	OperationID uuid.UUID       `json:"operation_id"`
	CountID     uuid.UUID       `json:"count_id"`
	ActorID     uuid.UUID       `json:"actor_id"`
	TenantID    uuid.UUID       `json:"tenant_id"`
	Action      string          `json:"action"`
	Outcome     string          `json:"outcome"`
	CommandHash string          `json:"command_hash"`
	ResolvedAt  time.Time       `json:"resolved_at"`
	Command     json.RawMessage `json:"command"`
	Receipt     *CountResult    `json:"receipt"`
}
type CountDetail struct {
	Check      CountHeader      `json:"check"`
	Equipment  []CountEquipment `json:"equipment"`
	Lines      []CountLine      `json:"lines"`
	Completion *CountResult     `json:"completion"`
}
type CountStockChange struct {
	EquipmentID uuid.UUID     `json:"equipment_id"`
	Before      StockSnapshot `json:"before"`
	After       StockSnapshot `json:"after"`
}
type CountResult struct {
	OperationID uuid.UUID          `json:"operation_id"`
	Action      string             `json:"action"`
	CountID     uuid.UUID          `json:"count_id"`
	ActorID     uuid.UUID          `json:"actor_id"`
	AcceptedAt  time.Time          `json:"accepted_at"`
	Reason      string             `json:"reason"`
	Check       CountHeader        `json:"check"`
	Lines       []CountLine        `json:"lines"`
	Changes     []CountStockChange `json:"changes"`
}
