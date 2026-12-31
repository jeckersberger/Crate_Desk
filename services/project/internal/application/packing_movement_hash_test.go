package application

import (
	"github.com/google/uuid"
	"testing"
)

func TestPackingMovementPreservesLegacyHashWithoutSelectors(t *testing.T) {
	type legacyMovement struct {
		OperationID uuid.UUID `json:"operation_id"`
		Action      string    `json:"action"`
		Quantity    int       `json:"quantity"`
		Disposition string    `json:"disposition,omitempty"`
		Notes       string    `json:"notes,omitempty"`
	}
	list, item, op := uuid.New(), uuid.New(), uuid.New()
	old := legacyMovement{OperationID: op, Action: "checkout", Quantity: 2, Notes: "same request"}
	current := PackingMovement{OperationID: op, Action: old.Action, Quantity: old.Quantity, Notes: old.Notes}
	before := packingHash("movement", list, item, old)
	if packingHash("movement", list, item, current) != before {
		t.Fatal("new optional fields broke persisted legacy hash")
	}
	location := uuid.New()
	current.LocationID = &location
	if packingHash("movement", list, item, current) == before {
		t.Fatal("location selector omitted from hash")
	}
	current.LocationID = nil
	current.SourceUnassigned = true
	if packingHash("movement", list, item, current) == before {
		t.Fatal("explicit unassigned source omitted from hash")
	}
}
