package postgres

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"strings"
	"unicode/utf8"
)

func canonicalDispatchCommand(action string, raw json.RawMessage) json.RawMessage {
	var v any
	switch action {
	case "create":
		v = &rental.CaseDispatchCreate{}
	case "policy":
		v = &rental.CasePolicyCommand{}
	default:
		v = &rental.CaseDispatchCommand{}
	}
	_ = json.Unmarshal(raw, v)
	b, _ := json.Marshal(v)
	return b
}

func dispatchLines(lines []rental.CaseDispatchPlanLine) error {
	if len(lines) == 0 || len(lines) > 500 {
		return badCommand("Eine Case-Ausgabe braucht 1 bis 500 verschiedene Geräte.")
	}
	seen := map[uuid.UUID]bool{}
	for _, l := range lines {
		if l.EquipmentID == uuid.Nil || l.AllocationID == uuid.Nil || seen[l.EquipmentID] || l.Quantity < 1 || l.Quantity > 1000000 || l.FromLocationID != nil && *l.FromLocationID == uuid.Nil {
			return badCommand("Eine Position der Case-Ausgabe ist ungültig oder doppelt. Bitte die Auswahl prüfen.")
		}
		seen[l.EquipmentID] = true
	}
	return nil
}
func ValidateCaseDispatch(action string, raw json.RawMessage) (uuid.UUID, error) {
	switch action {
	case "create":
		var c rental.CaseDispatchCreate
		if json.Unmarshal(raw, &c) != nil {
			return uuid.Nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
		}
		if c.OperationID == uuid.Nil || c.CaseID == uuid.Nil || c.ProjectID == uuid.Nil || c.ExpectedCaseRevision < 1 || c.ExpectedPolicyRevision < 0 || len(c.Notes) > 2000 || !utf8.ValidString(c.Notes) {
			return uuid.Nil, badCommand("Die Angaben zur Case-Ausgabe sind unvollständig oder ungültig. Bitte prüfen.")
		}
		return c.OperationID, dispatchLines(c.Lines)
	case "policy":
		var c rental.CasePolicyCommand
		if json.Unmarshal(raw, &c) != nil {
			return uuid.Nil, badCommand("Die Ausgaberegeln sind unvollständig oder ungültig. Bitte prüfen.")
		}
		if c.OperationID == uuid.Nil || c.ExpectedRevision < 0 || c.ExpectedRevision == 9223372036854775807 || c.ExpectedCaseRevision < 1 || strings.TrimSpace(c.CaseType) == "" || len(c.CaseType) > 200 || !utf8.ValidString(c.CaseType) || c.Items == nil || len(c.Items) > 500 {
			return uuid.Nil, badCommand("Die Ausgaberegeln sind unvollständig oder ungültig. Bitte prüfen.")
		}
		seen := map[uuid.UUID]bool{}
		for _, i := range c.Items {
			if i.EquipmentID == uuid.Nil || seen[i.EquipmentID] || i.RequirementLevel != "mandatory" && i.RequirementLevel != "recommended" && i.RequirementLevel != "optional" {
				return uuid.Nil, badCommand("Eine Ausgaberegel ist ungültig oder doppelt. Bitte prüfen.")
			}
			seen[i.EquipmentID] = true
		}
		return c.OperationID, nil
	}
	var c rental.CaseDispatchCommand
	if json.Unmarshal(raw, &c) != nil || c.OperationID == uuid.Nil || c.Action != action || c.ExpectedRevision < 1 || c.ExpectedRevision == 9223372036854775807 || len(c.Notes) > 2000 || !utf8.ValidString(c.Notes) {
		return uuid.Nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	switch action {
	case "replace":
		return c.OperationID, dispatchLines(c.Lines)
	case "prepare", "cancel":
	case "check":
		if len(c.Measurements) == 0 || len(c.Measurements) > 500 || c.Observations == nil || len(c.Observations) > 1000 {
			return uuid.Nil, badCommand("Bitte zuerst den Inhalt des Cases zählen.")
		}
		seen := map[uuid.UUID]bool{}
		for _, m := range c.Measurements {
			if m.EquipmentID == uuid.Nil || seen[m.EquipmentID] || m.Quantity != nil && (*m.Quantity < 0 || *m.Quantity > 1000000) {
				return uuid.Nil, badCommand("Eine gezählte Menge ist ungültig. Bitte prüfen.")
			}
			seen[m.EquipmentID] = true
		}
		for _, o := range c.Observations {
			if o.Kind == "rfid" && (o.Value != rfid.CanonicalTag(o.Value) || o.EquipmentID != nil && (o.RFIDRevision == nil || *o.RFIDRevision < 0)) || o.Kind != "rfid" && o.RFIDRevision != nil || o.EquipmentID == nil && o.RFIDRevision != nil {
				return uuid.Nil, badCommand("Ein gescannter Code konnte nicht eindeutig zugeordnet werden. Bitte erneut scannen.")
			}
			if o.Kind != "barcode" && o.Kind != "rfid" || o.Value == "" || len(o.Value) > 256 || !utf8.ValidString(o.Value) || o.EquipmentID != nil && *o.EquipmentID == uuid.Nil {
				return uuid.Nil, badCommand("Ein gescannter Code ist ungültig. Bitte erneut scannen.")
			}
		}
	case "checkout", "return":
		if c.ExpectedStockRevisions == nil || len(c.ExpectedStockRevisions) > 500 {
			return uuid.Nil, badCommand("Die Bestandsdaten fehlen. Bitte neu laden.")
		}
		seen := map[uuid.UUID]bool{}
		for _, s := range c.ExpectedStockRevisions {
			if s.EquipmentID == uuid.Nil || seen[s.EquipmentID] || s.ExpectedRevision < 0 {
				return uuid.Nil, badCommand("Die Bestandsdaten sind ungültig. Bitte neu laden.")
			}
			seen[s.EquipmentID] = true
		}
		if action == "checkout" {
			if c.CheckID == nil || *c.CheckID == uuid.Nil || len(c.CheckSHA256) != 64 || c.AcknowledgedWarningIDs == nil || len(c.AcknowledgedWarningIDs) > 500 {
				return uuid.Nil, badCommand("Die Inhaltsprüfung oder die Bestätigung der Warnungen fehlt. Bitte die Inhaltsprüfung erneut ausführen.")
			}
		} else {
			if c.Returns == nil || len(c.Returns) > 500 || c.ContainerReturned == nil || len(c.Returns) == 0 && !*c.ContainerReturned {
				return uuid.Nil, badCommand("Bitte Mengen für die Rückgabe angeben oder die Rückgabe des Cases auswählen.")
			}
			seen = map[uuid.UUID]bool{}
			for _, l := range c.Returns {
				if l.EquipmentID == uuid.Nil || seen[l.EquipmentID] || l.Quantity < 1 || l.Quantity > 1000000 || l.Disposition != "serviceable" && l.Disposition != "damaged" || l.ToLocationID != nil && *l.ToLocationID == uuid.Nil {
					return uuid.Nil, badCommand("Die Angaben zur Rückgabe sind ungültig oder doppelt. Bitte prüfen.")
				}
				seen[l.EquipmentID] = true
			}
		}
	default:
		return uuid.Nil, badCommand("Diese Aktion ist für Case-Ausgaben nicht möglich.")
	}
	return c.OperationID, nil
}
