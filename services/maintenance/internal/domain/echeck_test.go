package domain

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func number(v float64) *float64 { return &v }
func answer(v bool) *bool       { return &v }

func goodCheck() ECheckRecord {
	return ECheckRecord{
		EquipmentID: uuid.New(), CheckDate: "2026-04-10", PerformedBy: "Prüfer Test", TestStandard: "vde_0702",
		VisualInspectionOK: answer(true), FunctionalTestOK: answer(true),
		ProtectionConductorResistance: number(0.1), InsulationResistance: number(20), LeakageCurrent: number(0.4),
	}
}

func TestECheckEvaluate(t *testing.T) {
	cases := map[string]struct {
		change func(*ECheckRecord)
		want   string
	}{
		"alles in Ordnung":          {func(*ECheckRecord) {}, ResultPassed},
		"Schutzleiter am Grenzwert": {func(r *ECheckRecord) { r.ProtectionConductorResistance = number(0.3) }, ResultPassed},
		"Schutzleiter darüber":      {func(r *ECheckRecord) { r.ProtectionConductorResistance = number(0.301) }, ResultFailed},
		"Isolation am Grenzwert":    {func(r *ECheckRecord) { r.InsulationResistance = number(1) }, ResultPassed},
		"Isolation darunter":        {func(r *ECheckRecord) { r.InsulationResistance = number(0.99) }, ResultFailed},
		"Ableitstrom am Grenzwert":  {func(r *ECheckRecord) { r.LeakageCurrent = number(3.5) }, ResultPassed},
		"Ableitstrom darüber":       {func(r *ECheckRecord) { r.LeakageCurrent = number(3.51) }, ResultFailed},
		"Sichtprüfung schlecht":     {func(r *ECheckRecord) { r.VisualInspectionOK = answer(false) }, ResultFailed},
		"Funktion schlecht":         {func(r *ECheckRecord) { r.FunctionalTestOK = answer(false) }, ResultFailed},
		"Sichtprüfung fehlt":        {func(r *ECheckRecord) { r.VisualInspectionOK = nil }, ResultPending},
		"längere Leitung, begründet": {func(r *ECheckRecord) {
			r.ProtectionConductorResistance, r.ProtectionConductorLimit = number(0.5), number(0.6)
		}, ResultPassed},
		"keine Messwerte": {func(r *ECheckRecord) {
			r.ProtectionConductorResistance, r.InsulationResistance, r.LeakageCurrent = nil, nil, nil
		}, ResultPending},
	}
	for name, c := range cases {
		record := goodCheck()
		c.change(&record)
		if got := record.Evaluate(); got != c.want {
			t.Errorf("%s: %s, erwartet %s", name, got, c.want)
		}
	}
}

// Das Ergebnis des Prüfers darf strenger, aber nie milder als die Auswertung sein.
func TestECheckResultNeverMoreLenient(t *testing.T) {
	broken := func(r *ECheckRecord) { r.VisualInspectionOK = answer(false) }
	outOfLimit := func(r *ECheckRecord) { r.InsulationResistance = number(0.2) }
	cases := []struct {
		name, chosen string
		change       func(*ECheckRecord)
		want         error
		result       string
	}{
		{"bestanden", ResultPassed, func(*ECheckRecord) {}, nil, ResultPassed},
		{"strenger", ResultFailed, func(*ECheckRecord) {}, nil, ResultFailed},
		{"mit Auflage", ResultConditional, func(r *ECheckRecord) { r.Notes = "Kabel bald tauschen" }, nil, ResultConditional},
		{"Auflage fehlt", ResultConditional, func(*ECheckRecord) {}, ErrConditionRequired, ""},
		{"Sichtprüfung -> bestanden", ResultPassed, broken, ErrResultTooLenient, ""},
		{"Sichtprüfung -> bedingt", ResultConditional, broken, ErrResultTooLenient, ""},
		{"Messwert -> bestanden", ResultPassed, outOfLimit, ErrResultTooLenient, ""},
		{"Messwert -> nicht bestanden", ResultFailed, outOfLimit, nil, ResultFailed},
		{"ohne Angabe", "", outOfLimit, nil, ResultFailed},
		{"ohne Prüfungen", ResultPassed, func(r *ECheckRecord) { r.FunctionalTestOK = nil }, ErrInspectionsRequired, ""},
		{"unbekannt", "ok", func(*ECheckRecord) {}, ErrInvalidResult, ""},
	}
	for _, c := range cases {
		record := goodCheck()
		c.change(&record)
		if err := record.ApplyResult(c.chosen); !errors.Is(err, c.want) || record.Result != c.result {
			t.Errorf("%s: %v / %q", c.name, err, record.Result)
		}
	}
}

// Ein Prüfgerät liefert oft keine Sicht- und Funktionsprüfung.
func TestECheckImportedResult(t *testing.T) {
	bare := func(r *ECheckRecord) { r.VisualInspectionOK, r.FunctionalTestOK = nil, nil }
	cases := []struct {
		name, chosen string
		change       func(*ECheckRecord)
		want         error
		result       string
	}{
		{"vollständig", ResultPassed, func(*ECheckRecord) {}, nil, ResultPassed},
		{"ohne Sichtprüfung", ResultPassed, bare, nil, ResultPending},
		{"nicht bestanden ohne Sichtprüfung", ResultFailed, bare, nil, ResultFailed},
		{"nicht bestanden trotz guter Werte", ResultFailed, func(*ECheckRecord) {}, nil, ResultFailed},
		{"Messwert widerspricht", ResultPassed, func(r *ECheckRecord) { r.InsulationResistance = number(0.2) }, ErrResultTooLenient, ""},
		{"ohne Ergebnis, Messwert schlecht", "", func(r *ECheckRecord) { r.InsulationResistance = number(0.2) }, nil, ResultFailed},
		{"unbekannt", "ok", func(*ECheckRecord) {}, ErrInvalidResult, ""},
	}
	for _, c := range cases {
		record := goodCheck()
		c.change(&record)
		if err := record.ApplyImported(c.chosen); !errors.Is(err, c.want) || record.Result != c.result {
			t.Errorf("%s: %v / %q", c.name, err, record.Result)
		}
	}
}

func TestECheckValidate(t *testing.T) {
	early, invalid := "2026-04-10", "morgen"
	cases := map[string]struct {
		change func(*ECheckRecord)
		want   error
	}{
		"gültig":               {func(*ECheckRecord) {}, nil},
		"ohne Gerät":           {func(r *ECheckRecord) { r.EquipmentID = uuid.Nil }, ErrEquipmentRequired},
		"ohne Datum":           {func(r *ECheckRecord) { r.CheckDate = "" }, ErrCheckDateRequired},
		"Zukunft":              {func(r *ECheckRecord) { r.CheckDate = "2026-04-11" }, ErrCheckDateFuture},
		"Folgetermin gleich":   {func(r *ECheckRecord) { r.NextCheckDate = &early }, ErrNextCheckDate},
		"Folgetermin ungültig": {func(r *ECheckRecord) { r.NextCheckDate = &invalid }, ErrInvalidDate},
		"Norm":                 {func(r *ECheckRecord) { r.TestStandard = "din" }, ErrInvalidTestStandard},
		"negativ":              {func(r *ECheckRecord) { r.LeakageCurrent = number(-1) }, ErrInvalidMeasurement},
		"ohne Prüfer":          {func(r *ECheckRecord) { r.PerformedBy = " " }, ErrInspectorRequired},
		"Grenzwert zu hoch":    {func(r *ECheckRecord) { r.ProtectionConductorLimit, r.LimitReason = number(1.1), "50 m" }, ErrInvalidLimit},
		"Grenzwert ohne Grund": {func(r *ECheckRecord) { r.ProtectionConductorLimit = number(0.6) }, ErrLimitReasonRequired},
		"Grenzwert begründet":  {func(r *ECheckRecord) { r.ProtectionConductorLimit, r.LimitReason = number(0.6), "25 m" }, nil},
	}
	for name, c := range cases {
		record := goodCheck()
		c.change(&record)
		if err := record.Validate(testNow); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, erwartet %v", name, err, c.want)
		}
	}
}
