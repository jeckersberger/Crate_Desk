package domain

import (
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	LockOpenRepair   = "open_repair"
	LockFailedECheck = "failed_echeck"

	maxHoldReason = 255
)

// holdSources übersetzt den Sperrgrund in die Quellenangabe des Inventar-Dienstes.
var holdSources = map[string]string{LockOpenRepair: "repair", LockFailedECheck: "echeck"}

// EquipmentLock verbindet einen Vorgang der Werkstatt mit seiner Sperre im Inventar.
type EquipmentLock struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Reason      string    `json:"reason"` // LockOpenRepair oder LockFailedECheck
	ReferenceID uuid.UUID `json:"reference_id"`
	Detail      string    `json:"detail,omitempty"`
	Since       string    `json:"since,omitempty"`
	// Needed: Der Vorgang verbietet den Verleih weiterhin.
	Needed bool `json:"needed"`
	// Active: Im Inventar ist eine Sperre für diesen Vorgang gesetzt.
	Active   bool `json:"active"`
	Quantity int  `json:"quantity"`
	// Saved ist false, wenn es zur Sperre keinen gespeicherten Vorgang gibt.
	Saved bool `json:"saved"`
}

// Hold beschreibt die Sperre für den Inventar-Dienst.
func (l EquipmentLock) Hold(quantity int) Hold {
	reason := "Reparatur: " + l.Detail
	if l.Reason == LockFailedECheck {
		reason = "E-Check nicht bestanden"
		if l.Detail != "" {
			reason += ": " + l.Detail
		}
	}
	if utf8.RuneCountInString(reason) > maxHoldReason {
		reason = string([]rune(reason)[:maxHoldReason])
	}
	return Hold{EquipmentID: l.EquipmentID, ReferenceID: l.ReferenceID, Source: holdSources[l.Reason], Quantity: quantity, Reason: reason}
}

// Hold ist eine Verleihsperre im Inventar.
type Hold struct {
	EquipmentID uuid.UUID
	ReferenceID uuid.UUID
	Source      string
	Quantity    int
	Reason      string
}

// IsOurs meldet, ob die Sperre aus Reparatur oder E-Check stammt.
func (h Hold) IsOurs() bool {
	return h.Source == holdSources[LockOpenRepair] || h.Source == holdSources[LockFailedECheck]
}

// Lock ordnet eine Sperre ohne auffindbaren Vorgang einem Grund zu.
func (h Hold) Lock() EquipmentLock {
	lock := EquipmentLock{EquipmentID: h.EquipmentID, ReferenceID: h.ReferenceID, Reason: LockOpenRepair, Detail: h.Reason, Active: true, Quantity: h.Quantity}
	if h.Source == holdSources[LockFailedECheck] {
		lock.Reason = LockFailedECheck
	}
	return lock
}

// Equipment enthält die Angaben des Inventars, die eine Sperre braucht.
type Equipment struct {
	ID       uuid.UUID
	Quantity int
}

// HoldQuantity prüft die gewünschte Sperrmenge. Ohne Angabe gilt der ganze Bestand.
func (e Equipment) HoldQuantity(wanted *int) (int, error) {
	total := max(e.Quantity, 1)
	if wanted == nil {
		return total, nil
	}
	if *wanted < 1 || *wanted > total {
		return 0, ErrHoldQuantity
	}
	return *wanted, nil
}

// IsSingle meldet, ob der Artikel aus einem Stück besteht. Nur dann betrifft
// eine bestandene Prüfung sicher dasselbe Stück wie die nicht bestandene.
func (e Equipment) IsSingle() bool { return e.Quantity <= 1 }
