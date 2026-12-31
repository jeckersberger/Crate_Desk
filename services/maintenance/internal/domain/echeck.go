package domain

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	ResultPending     = "pending"
	ResultPassed      = "passed"
	ResultConditional = "conditional"
	ResultFailed      = "failed"

	maxMeasurement = 999999
)

// ECheckLimits sind die einzigen im System hinterlegten Grenzwerte. Es sind
// übliche Richtwerte für Geräte der Schutzklasse I mit kurzer Leitung. Welche
// Werte im Einzelfall gelten, legt die prüfende Fachkraft fest.
type ECheckLimits struct {
	ProtectionConductorMaxOhm       float64 `json:"protection_conductor_max_ohm"`
	ProtectionConductorCustomMaxOhm float64 `json:"protection_conductor_custom_max_ohm"`
	InsulationMinMOhm               float64 `json:"insulation_min_mohm"`
	LeakageCurrentMaxMA             float64 `json:"leakage_current_max_ma"`
}

// StandardECheckLimits gelten einschließlich der Randwerte als eingehalten.
var StandardECheckLimits = ECheckLimits{
	ProtectionConductorMaxOhm:       0.3,
	ProtectionConductorCustomMaxOhm: 1.0,
	InsulationMinMOhm:               1.0,
	LeakageCurrentMaxMA:             3.5,
}

// ECheckRecord ist das unveränderliche Protokoll einer elektrischen Prüfung.
type ECheckRecord struct {
	ID              uuid.UUID `json:"id"`
	TenantID        uuid.UUID `json:"tenant_id"`
	EquipmentID     uuid.UUID `json:"equipment_id"`
	CheckDate       string    `json:"check_date"`
	NextCheckDate   *string   `json:"next_check_date,omitempty"`
	Result          string    `json:"result"`
	TestStandard    string    `json:"test_standard,omitempty"`
	PerformedBy     string    `json:"performed_by,omitempty"`
	MeasuringDevice string    `json:"measuring_device,omitempty"`
	// nil bedeutet: nicht erfasst (Altbestand oder unvollständige Prüfung).
	VisualInspectionOK            *bool    `json:"visual_inspection_ok,omitempty"`
	FunctionalTestOK              *bool    `json:"functional_test_ok,omitempty"`
	ProtectionConductorResistance *float64 `json:"protection_conductor_resistance,omitempty"`
	InsulationResistance          *float64 `json:"insulation_resistance,omitempty"`
	LeakageCurrent                *float64 `json:"leakage_current,omitempty"`
	ProtectionConductorLimit      *float64 `json:"protection_conductor_limit,omitempty"`
	LimitReason                   string   `json:"limit_reason,omitempty"`
	Notes                         string   `json:"notes,omitempty"`
	// HoldActive: Im Inventar ist wegen dieser Prüfung eine Verleihsperre gesetzt.
	HoldActive   bool       `json:"hold_active"`
	HoldQuantity int        `json:"hold_quantity"`
	CreatedBy    *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Lock beschreibt die Prüfung als Sperrgrund.
func (r *ECheckRecord) Lock() EquipmentLock {
	return EquipmentLock{EquipmentID: r.EquipmentID, Reason: LockFailedECheck, ReferenceID: r.ID, Detail: r.Notes,
		Needed: r.Result == ResultFailed, Active: r.HoldActive, Quantity: r.HoldQuantity}
}

// SameRequest vergleicht die Angaben beim Anlegen, um eine Wiederholung zu erkennen.
// Messwerte zählen auf die gespeicherten vier Nachkommastellen.
func (r *ECheckRecord) SameRequest(other *ECheckRecord) bool {
	return r.EquipmentID == other.EquipmentID && r.CheckDate == other.CheckDate && r.Result == other.Result &&
		r.TestStandard == other.TestStandard && r.PerformedBy == other.PerformedBy && r.Notes == other.Notes &&
		sameMeasurement(r.ProtectionConductorResistance, other.ProtectionConductorResistance) &&
		sameMeasurement(r.InsulationResistance, other.InsulationResistance) &&
		sameMeasurement(r.LeakageCurrent, other.LeakageCurrent)
}

// MeasurementText schreibt einen Messwert so genau, wie er gespeichert wird.
func MeasurementText(value *float64) string {
	if value == nil {
		return "-"
	}
	return strconv.FormatFloat(*value, 'f', 4, 64)
}

func sameMeasurement(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return math.Abs(*a-*b) < 0.0001
}

type ECheckFilter struct {
	Page        int
	PerPage     int
	EquipmentID *uuid.UUID
}

// Evaluate wertet Sichtprüfung, Funktionsprüfung und Messwerte aus. "passed"
// setzt voraus, dass alles davon vorliegt und in Ordnung ist.
func (r *ECheckRecord) Evaluate() string {
	conductorLimit := StandardECheckLimits.ProtectionConductorMaxOhm
	if r.ProtectionConductorLimit != nil {
		conductorLimit = *r.ProtectionConductorLimit
	}
	if isFalse(r.VisualInspectionOK) || isFalse(r.FunctionalTestOK) ||
		r.ProtectionConductorResistance != nil && *r.ProtectionConductorResistance > conductorLimit ||
		r.InsulationResistance != nil && *r.InsulationResistance < StandardECheckLimits.InsulationMinMOhm ||
		r.LeakageCurrent != nil && *r.LeakageCurrent > StandardECheckLimits.LeakageCurrentMaxMA {
		return ResultFailed
	}
	if r.VisualInspectionOK == nil || r.FunctionalTestOK == nil || !r.hasMeasurement() {
		return ResultPending
	}
	return ResultPassed
}

func (r *ECheckRecord) hasMeasurement() bool {
	return r.ProtectionConductorResistance != nil || r.InsulationResistance != nil || r.LeakageCurrent != nil
}

// ApplyResult übernimmt das Ergebnis des Prüfers nur, wenn es gleich streng
// oder strenger ist als die Auswertung. Ohne Angabe gilt die Auswertung.
func (r *ECheckRecord) ApplyResult(chosen string) error {
	evaluated := r.Evaluate()
	switch chosen {
	case "":
		r.Result = evaluated
		return nil
	case ResultPassed, ResultConditional, ResultFailed:
	default:
		return ErrInvalidResult
	}
	if r.VisualInspectionOK == nil || r.FunctionalTestOK == nil {
		return ErrInspectionsRequired
	}
	if chosen != ResultFailed && evaluated == ResultFailed {
		return ErrResultTooLenient
	}
	if chosen == ResultPassed && evaluated == ResultPending {
		return ErrMeasurementMissing
	}
	if chosen == ResultConditional && r.Notes == "" {
		return ErrConditionRequired
	}
	r.Result = chosen
	return nil
}

// ApplyImported übernimmt das Ergebnis eines Prüfgeräts. Anders als im Formular
// darf eine Angabe fehlen: Das Protokoll gilt dann als unvollständig. „Nicht
// bestanden“ gilt immer, „Bestanden“ nie gegen einen schlechten Messwert.
func (r *ECheckRecord) ApplyImported(chosen string) error {
	switch evaluated := r.Evaluate(); {
	case chosen == ResultFailed:
		r.Result = ResultFailed
	case chosen == ResultConditional:
		return r.ApplyResult(chosen)
	case chosen != ResultPassed && chosen != "":
		return ErrInvalidResult
	case chosen == ResultPassed && evaluated == ResultFailed:
		return ErrResultTooLenient
	default:
		r.Result = evaluated
	}
	return nil
}

// Validate bereinigt und prüft die Eingaben; today ist der Tag am Betriebsort.
func (r *ECheckRecord) Validate(today time.Time) error {
	var err error
	if r.EquipmentID == uuid.Nil {
		return ErrEquipmentRequired
	}
	if strings.TrimSpace(r.CheckDate) == "" {
		return ErrCheckDateRequired
	}
	if r.CheckDate, err = CleanDate(r.CheckDate); err != nil {
		return err
	}
	if r.CheckDate > today.Format(dateLayout) {
		return ErrCheckDateFuture
	}
	if r.NextCheckDate != nil && strings.TrimSpace(*r.NextCheckDate) == "" {
		r.NextCheckDate = nil
	}
	if r.NextCheckDate != nil {
		next, dateErr := CleanDate(*r.NextCheckDate)
		if dateErr != nil {
			return dateErr
		}
		if next <= r.CheckDate {
			return ErrNextCheckDate
		}
		r.NextCheckDate = &next
	}
	switch r.TestStandard {
	case "", "vde_0701", "vde_0702":
	default:
		return ErrInvalidTestStandard
	}
	for _, value := range []*float64{r.ProtectionConductorResistance, r.InsulationResistance, r.LeakageCurrent} {
		if value != nil && (math.IsNaN(*value) || *value < 0 || *value > maxMeasurement) {
			return ErrInvalidMeasurement
		}
	}
	r.PerformedBy = strings.TrimSpace(r.PerformedBy)
	if r.PerformedBy == "" {
		return ErrInspectorRequired
	}
	r.Notes, r.LimitReason = strings.TrimSpace(r.Notes), strings.TrimSpace(r.LimitReason)
	r.MeasuringDevice = strings.TrimSpace(r.MeasuringDevice)
	return r.validateLimit()
}

func (r *ECheckRecord) validateLimit() error {
	if r.ProtectionConductorLimit == nil {
		r.LimitReason = ""
		return nil
	}
	limit := *r.ProtectionConductorLimit
	if math.IsNaN(limit) || limit <= 0 || limit > StandardECheckLimits.ProtectionConductorCustomMaxOhm {
		return ErrInvalidLimit
	}
	if r.LimitReason == "" {
		return ErrLimitReasonRequired
	}
	return nil
}

func isFalse(value *bool) bool { return value != nil && !*value }
