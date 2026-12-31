package rental

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"time"
)

type FlightcaseResolve struct {
	CaseID  *uuid.UUID      `json:"case_id"`
	Action  string          `json:"action"`
	Command json.RawMessage `json:"command"`
}
type FlightcaseResolution struct {
	OperationID uuid.UUID       `json:"operation_id"`
	CaseID      *uuid.UUID      `json:"case_id"`
	TenantID    uuid.UUID       `json:"tenant_id"`
	ActorID     uuid.UUID       `json:"actor_id"`
	Action      string          `json:"action"`
	Outcome     string          `json:"outcome"`
	ResolvedAt  time.Time       `json:"resolved_at"`
	Command     json.RawMessage `json:"command"`
	Receipt     json.RawMessage `json:"receipt"`
}

// Flightcase checks identify contents; they never book stock or rental custody.
type FlightcaseExpected struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Quantity    int64     `json:"quantity"`
}
type FlightcaseCreate struct {
	OperationID uuid.UUID            `json:"operation_id"`
	Name        string               `json:"name"`
	Barcode     string               `json:"barcode"`
	Description string               `json:"description"`
	Items       []FlightcaseExpected `json:"items"`
}
type FlightcaseCommand struct {
	OperationID      uuid.UUID            `json:"operation_id"`
	Action           string               `json:"action"`
	ExpectedRevision int64                `json:"expected_revision"`
	Name             string               `json:"name,omitempty"`
	Barcode          string               `json:"barcode,omitempty"`
	Description      string               `json:"description,omitempty"`
	Items            []FlightcaseExpected `json:"items,omitempty"`
}
type FlightcaseHeader struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	Name        string    `json:"name"`
	Barcode     string    `json:"barcode"`
	Description string    `json:"description"`
	IsActive    bool      `json:"is_active"`
	Revision    int64     `json:"revision"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
type FlightcaseIdentity struct {
	EquipmentID uuid.UUID     `json:"equipment_id"`
	Name        string        `json:"name"`
	Barcode     string        `json:"barcode"`
	RFID        rfid.Snapshot `json:"rfid"`
}
type FlightcaseSnapshotItem struct {
	FlightcaseIdentity
	Quantity int64 `json:"quantity"`
}
type FlightcaseSnapshot struct {
	Case         FlightcaseHeader         `json:"case"`
	Items        []FlightcaseSnapshotItem `json:"items"`
	SHA256       string                   `json:"sha256"`
	ManifestJSON string                   `json:"manifest_json"`
}
type FlightcaseManagementResult struct {
	OperationID uuid.UUID          `json:"operation_id"`
	ActorID     uuid.UUID          `json:"actor_id"`
	Action      string             `json:"action"`
	AcceptedAt  time.Time          `json:"accepted_at"`
	Snapshot    FlightcaseSnapshot `json:"snapshot"`
}
type FlightcaseMeasured struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Quantity    *int64    `json:"quantity"`
}

// Observations are evidence, not unit counts. Resolved RFID observations require
// the revision from the identity snapshot. Unresolved observations use null IDs.
type FlightcaseObservation struct {
	Kind         string     `json:"kind"`
	Value        string     `json:"value"`
	EquipmentID  *uuid.UUID `json:"equipment_id"`
	RFIDRevision *int64     `json:"rfid_revision,omitempty"`
}
type FlightcaseCheck struct {
	OperationID      uuid.UUID               `json:"operation_id"`
	ExpectedRevision int64                   `json:"expected_revision"`
	SnapshotSHA256   string                  `json:"snapshot_sha256"`
	Measurements     []FlightcaseMeasured    `json:"measurements"`
	Observations     []FlightcaseObservation `json:"observations"`
	Notes            string                  `json:"notes"`
}
type FlightcaseCheckLine struct {
	FlightcaseIdentity
	ExpectedQuantity int64  `json:"expected_quantity"`
	ActualQuantity   *int64 `json:"actual_quantity"`
	MissingQuantity  int64  `json:"missing_quantity"`
	ExtraQuantity    int64  `json:"extra_quantity"`
}
type FlightcaseReport struct {
	ID           uuid.UUID               `json:"id"`
	OperationID  uuid.UUID               `json:"operation_id"`
	TenantID     uuid.UUID               `json:"tenant_id"`
	CaseID       uuid.UUID               `json:"case_id"`
	ActorID      uuid.UUID               `json:"actor_id"`
	AcceptedAt   time.Time               `json:"accepted_at"`
	Status       string                  `json:"status"`
	Snapshot     FlightcaseSnapshot      `json:"snapshot"`
	Lines        []FlightcaseCheckLine   `json:"lines"`
	Observations []FlightcaseObservation `json:"observations"`
	Notes        string                  `json:"notes"`
	SHA256       string                  `json:"sha256"`
	ManifestJSON string                  `json:"manifest_json"`
}
