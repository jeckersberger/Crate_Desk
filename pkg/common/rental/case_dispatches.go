package rental

import (
	"encoding/json"
	"github.com/google/uuid"
	"time"
)

// Policy is separate from legacy hashed case snapshots. Default levels are mandatory.
type CasePolicyItem struct {
	EquipmentID      uuid.UUID `json:"equipment_id"`
	RequirementLevel string    `json:"requirement_level"`
}
type CasePolicy struct {
	CaseID   uuid.UUID        `json:"case_id"`
	TenantID uuid.UUID        `json:"tenant_id"`
	Revision int64            `json:"revision"`
	CaseType string           `json:"case_type"`
	Items    []CasePolicyItem `json:"items"`
}
type CasePolicyCommand struct {
	OperationID          uuid.UUID        `json:"operation_id"`
	ExpectedRevision     int64            `json:"expected_revision"`
	ExpectedCaseRevision int64            `json:"expected_case_revision"`
	CaseType             string           `json:"case_type"`
	Items                []CasePolicyItem `json:"items"`
}
type CaseDispatchPlanLine struct {
	EquipmentID    uuid.UUID  `json:"equipment_id"`
	AllocationID   uuid.UUID  `json:"allocation_id"`
	Quantity       int64      `json:"quantity"`
	FromLocationID *uuid.UUID `json:"from_location_id"`
}
type CaseDispatchCreate struct {
	OperationID            uuid.UUID              `json:"operation_id"`
	CaseID                 uuid.UUID              `json:"case_id"`
	ProjectID              uuid.UUID              `json:"project_id"`
	ExpectedCaseRevision   int64                  `json:"expected_case_revision"`
	ExpectedPolicyRevision int64                  `json:"expected_policy_revision"`
	Lines                  []CaseDispatchPlanLine `json:"lines"`
	Notes                  string                 `json:"notes"`
}
type CaseDispatchLine struct {
	CaseDispatchPlanLine
	CheckedOut      int64 `json:"checked_out"`
	Returned        int64 `json:"returned"`
	ReturnedDamaged int64 `json:"returned_damaged"`
	Outstanding     int64 `json:"outstanding"`
}
type CaseDispatch struct {
	ID                uuid.UUID                `json:"id"`
	TenantID          uuid.UUID                `json:"tenant_id"`
	CaseID            uuid.UUID                `json:"case_id"`
	ProjectID         uuid.UUID                `json:"project_id"`
	ActorID           uuid.UUID                `json:"actor_id"`
	Revision          int64                    `json:"revision"`
	Status            string                   `json:"status"`
	ContainerReturned bool                     `json:"container_returned"`
	CreatedAt         time.Time                `json:"created_at"`
	UpdatedAt         time.Time                `json:"updated_at"`
	Notes             string                   `json:"notes"`
	Snapshot          FlightcaseSnapshot       `json:"snapshot"`
	Policy            CasePolicy               `json:"policy"`
	Lines             []CaseDispatchLine       `json:"lines"`
	Check             *CaseDispatchCheckReport `json:"check"`
}
type CaseDispatchDecision struct {
	EquipmentID      uuid.UUID `json:"equipment_id"`
	RequirementLevel string    `json:"requirement_level"`
	ExpectedQuantity int64     `json:"expected_quantity"`
	ActualQuantity   *int64    `json:"actual_quantity"`
	BoundQuantity    int64     `json:"bound_quantity"`
	MissingQuantity  int64     `json:"missing_quantity"`
	Severity         string    `json:"severity"`
	Code             string    `json:"code"`
}
type CaseDispatchCheckReport struct {
	ID               uuid.UUID               `json:"id"`
	DispatchID       uuid.UUID               `json:"dispatch_id"`
	DispatchRevision int64                   `json:"dispatch_revision"`
	ActorID          uuid.UUID               `json:"actor_id"`
	AcceptedAt       time.Time               `json:"accepted_at"`
	Eligible         bool                    `json:"eligible"`
	Decisions        []CaseDispatchDecision  `json:"decisions"`
	WarningIDs       []string                `json:"warning_ids"`
	Measurements     []FlightcaseMeasured    `json:"measurements"`
	Observations     []FlightcaseObservation `json:"observations"`
	SHA256           string                  `json:"sha256"`
	ManifestJSON     string                  `json:"manifest_json"`
}
type CaseDispatchReturn struct {
	EquipmentID  uuid.UUID  `json:"equipment_id"`
	Quantity     int64      `json:"quantity"`
	Disposition  string     `json:"disposition"`
	ToLocationID *uuid.UUID `json:"to_location_id"`
}

// Actions: replace, prepare, check, checkout, return, cancel. Only fields of that action are accepted.
type CaseDispatchCommand struct {
	OperationID            uuid.UUID               `json:"operation_id"`
	Action                 string                  `json:"action"`
	ExpectedRevision       int64                   `json:"expected_revision"`
	Lines                  []CaseDispatchPlanLine  `json:"lines,omitempty"`
	Notes                  string                  `json:"notes,omitempty"`
	Measurements           []FlightcaseMeasured    `json:"measurements,omitempty"`
	Observations           []FlightcaseObservation `json:"observations,omitempty"`
	CheckID                *uuid.UUID              `json:"check_id,omitempty"`
	CheckSHA256            string                  `json:"check_sha256,omitempty"`
	AcknowledgedWarningIDs []string                `json:"acknowledged_warning_ids,omitempty"`
	ExpectedStockRevisions []TransferStockRevision `json:"expected_stock_revisions,omitempty"`
	Returns                []CaseDispatchReturn    `json:"returns,omitempty"`
	ContainerReturned      *bool                   `json:"container_returned,omitempty"`
}
type CaseDispatchMovement struct {
	EquipmentID uuid.UUID     `json:"equipment_id"`
	Quantity    int64         `json:"quantity"`
	Disposition string        `json:"disposition"`
	Result      Result        `json:"result"`
	Before      StockSnapshot `json:"before"`
	After       StockSnapshot `json:"after"`
}
type CaseDispatchReceipt struct {
	OperationID  uuid.UUID              `json:"operation_id"`
	TenantID     uuid.UUID              `json:"tenant_id"`
	ActorID      uuid.UUID              `json:"actor_id"`
	Action       string                 `json:"action"`
	AcceptedAt   time.Time              `json:"accepted_at"`
	Dispatch     *CaseDispatch          `json:"dispatch"`
	Policy       *CasePolicy            `json:"policy"`
	Movements    []CaseDispatchMovement `json:"movements"`
	SHA256       string                 `json:"sha256"`
	ManifestJSON string                 `json:"manifest_json"`
}

// Target is null for create, case ID for policy, dispatch ID for all other actions.
type CaseDispatchResolve struct {
	TargetID *uuid.UUID      `json:"target_id"`
	Action   string          `json:"action"`
	Command  json.RawMessage `json:"command"`
}
type CaseDispatchResolution struct {
	OperationID uuid.UUID            `json:"operation_id"`
	TenantID    uuid.UUID            `json:"tenant_id"`
	ActorID     uuid.UUID            `json:"actor_id"`
	TargetID    *uuid.UUID           `json:"target_id"`
	Action      string               `json:"action"`
	Outcome     string               `json:"outcome"`
	ResolvedAt  time.Time            `json:"resolved_at"`
	Command     json.RawMessage      `json:"command"`
	Receipt     *CaseDispatchReceipt `json:"receipt"`
}
