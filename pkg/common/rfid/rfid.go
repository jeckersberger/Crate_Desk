package rfid

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	Bind   = "bind"
	Unbind = "unbind"
)

type Command struct {
	OperationID      uuid.UUID `json:"operation_id"`
	Action           string    `json:"action"`
	ExpectedRevision *int64    `json:"expected_revision"`
	Reason           string    `json:"reason"`
	RFIDTag          *string   `json:"rfid_tag,omitempty"`
}

type Snapshot struct {
	EquipmentID  uuid.UUID `json:"equipment_id"`
	RFIDRevision int64     `json:"rfid_revision"`
	RFIDTag      *string   `json:"rfid_tag"`
}

type Result struct {
	OperationID uuid.UUID `json:"operation_id"`
	Action      string    `json:"action"`
	Reason      string    `json:"reason"`
	ActorID     uuid.UUID `json:"actor_id"`
	AcceptedAt  time.Time `json:"accepted_at"`
	Before      Snapshot  `json:"before"`
	After       Snapshot  `json:"after"`
}

func CanonicalTag(tag string) string { return strings.ToUpper(strings.TrimSpace(tag)) }
