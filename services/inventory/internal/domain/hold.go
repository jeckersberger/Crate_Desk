package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Sources of a rental hold.
const (
	HoldECheck = "echeck"
	HoldRepair = "repair"

	MaxHoldReason = 2000
)

var holdLabels = map[string]string{HoldECheck: "E-Check nicht bestanden", HoldRepair: "Reparatur offen"}

// EquipmentHold keeps material out of the rental until its reference (an
// electrical test or a workshop task) is settled.
type EquipmentHold struct {
	EquipmentID uuid.UUID  `json:"equipment_id"`
	ReferenceID uuid.UUID  `json:"reference_id"`
	Source      string     `json:"source"`
	Quantity    int        `json:"quantity"`
	Reason      string     `json:"reason"`
	Active      bool       `json:"active"`
	CreatedBy   *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UpdatedBy   *uuid.UUID `json:"updated_by,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
	ReleasedBy  *uuid.UUID `json:"released_by,omitempty"`
	ReleasedAt  *time.Time `json:"released_at,omitempty"`
}

// HoldEvent is one change of a hold: who set, changed or released it and when.
type HoldEvent struct {
	ID        uuid.UUID     `json:"id"`
	Action    string        `json:"action"`
	ActorID   uuid.UUID     `json:"actor_id"`
	CreatedAt time.Time     `json:"created_at"`
	Hold      EquipmentHold `json:"hold"`
}

// HoldRequest is the wanted state of a hold. Without a quantity the whole stock is held.
type HoldRequest struct {
	Source   string `json:"source"`
	Quantity *int   `json:"quantity"`
	Reason   string `json:"reason"`
}

// Valid reports whether the request can be applied to any equipment.
func (r HoldRequest) Valid() bool {
	return holdLabels[r.Source] != "" && (r.Quantity == nil || *r.Quantity > 0) &&
		utf8.ValidString(r.Reason) && utf8.RuneCountInString(r.Reason) <= MaxHoldReason
}

// Label describes the hold for messages: its reason, or else its source.
func (h EquipmentHold) Label() string {
	if reason := strings.TrimSpace(h.Reason); reason != "" {
		return reason
	}
	return holdLabels[h.Source]
}

// HeldQuantity is the stock that holds take away on top of the blocked stock.
// Damaged returns are blocked already and get their workshop task afterwards:
// repair holds therefore cover blocked units first. A failed electrical test
// always counts in addition.
func HeldQuantity(holds []EquipmentHold, total, blocked int64) int64 {
	var repair, echeck int64
	for _, h := range holds {
		if h.Source == HoldRepair {
			repair += int64(h.Quantity)
		} else {
			echeck += int64(h.Quantity)
		}
	}
	return max(0, min(max(0, repair-max(0, blocked))+echeck, total-blocked))
}

// Origins of a damage report.
const (
	DamageFromReturn    = "return"
	DamageFromWarehouse = "warehouse"
)

// OpenDamage is damaged stock that is still blocked and has no workshop task.
// The task takes the operation id as its own, so each report leads to one task.
type OpenDamage struct {
	OperationID   uuid.UUID  `json:"operation_id"`
	EquipmentID   uuid.UUID  `json:"equipment_id"`
	EquipmentName string     `json:"equipment_name"`
	Origin        string     `json:"origin"`
	Quantity      int        `json:"quantity"`
	Notes         string     `json:"notes"`
	ProjectID     *uuid.UUID `json:"project_id,omitempty"`
	ReportedAt    time.Time  `json:"reported_at"`
}
