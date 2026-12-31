package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

func TestECheckImport(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	service := application.NewECheckService(f.echecks, f.holdsSvc, f.remote, f.calendar, zerolog.Nop())
	repaired, broken, plain := uuid.New(), uuid.New(), uuid.New()
	row := func(equipment uuid.UUID, day int, clock, result string, insulation float64) application.ECheckImportRow {
		return application.ECheckImportRow{CheckTime: clock, CreateECheckRequest: application.CreateECheckRequest{
			EquipmentID: equipment, CheckDate: f.day(day), PerformedBy: "Prüfer Test", Result: result,
			VisualInspectionOK: ptr(result != "failed"), FunctionalTestOK: ptr(true), InsulationResistance: &insulation,
		}}
	}
	unclear := row(plain, -3, "", "passed", 12)
	unclear.VisualInspectionOK = nil
	rows := []application.ECheckImportRow{
		row(repaired, -20, "", "failed", 0.4),     // später bestanden: darf nicht sperren
		row(repaired, -2, "09:00", "failed", 0.5), // am selben Tag repariert
		row(repaired, -2, "15:00", "passed", 80),
		row(broken, -5, "", "passed", 50),
		row(broken, -1, "", "failed", 0.1),
		unclear,
		row(plain, -4, "", "passed", 0.2), // Messwert widerspricht dem Ergebnis
		row(plain, 3, "", "passed", 20),   // Zukunft
	}
	run := func(dry bool) []application.ECheckImportResult {
		t.Helper()
		results, err := service.Import(ctx, f.actor(f.tenant), application.ECheckImportRequest{DryRun: dry, Rows: rows})
		if err != nil {
			t.Fatal(err)
		}
		return results
	}
	expect := func(step string, results []application.ECheckImportResult, good string) {
		t.Helper()
		for i, r := range results {
			want := good
			if i >= 6 {
				want = application.ImportRejected
			}
			if r.Status != want || (want == application.ImportRejected) != (r.Message != "") {
				t.Errorf("%s, Zeile %d: %+v", step, i, r)
			}
		}
	}

	expect("Vorschau", run(true), application.ImportReady)
	if records, total, err := f.echecks.List(ctx, f.tenant, domain.ECheckFilter{Page: 1, PerPage: 50}); err != nil || total != 0 {
		t.Fatalf("Vorschau hat gespeichert: %+v, %v", records, err)
	}
	saved := run(false)
	expect("Übernahme", saved, application.ImportSaved)
	if saved[0].HoldActive || !saved[0].Later || !saved[4].HoldActive || saved[5].Result != domain.ResultPending {
		t.Errorf("Übernahme: %+v", saved)
	}
	locks, err := f.holds.List(ctx, f.tenant, nil)
	if err != nil || len(locks) != 1 || locks[0].EquipmentID != broken || !locks[0].Needed {
		t.Errorf("Sperren %+v, %v", locks, err)
	}
	if latest, err := f.echecks.ListByEquipment(ctx, repaired, f.tenant); err != nil || len(latest) != 3 || latest[0].Result != domain.ResultPassed {
		t.Errorf("letzte Prüfung %+v, %v", latest, err)
	}
	expect("zweites Mal", run(false), application.ImportDuplicate)

	// Eine alte bestandene Prüfung hebt die Sperre der neueren nicht auf.
	rows = []application.ECheckImportRow{row(broken, -9, "", "passed", 33)}
	if late := run(false); late[0].Status != application.ImportSaved || !late[0].Later {
		t.Errorf("Nachtrag %+v", late)
	}
	if locks, _ := f.holds.List(ctx, f.tenant, &broken); len(locks) != 1 || !locks[0].Active {
		t.Errorf("Sperre nach Nachtrag %+v", locks)
	}

	// Fällt das Inventar aus, gilt nichts als übernommen.
	f.remote.down = true
	rows = []application.ECheckImportRow{row(plain, -1, "", "failed", 0.1)}
	if _, err := service.Import(ctx, f.actor(f.tenant), application.ECheckImportRequest{Rows: rows}); !errors.Is(err, domain.ErrInventoryUnavailable) {
		t.Errorf("Inventar nicht erreichbar: %v", err)
	}
	f.remote.down = false
	if again := run(false); again[0].Status != application.ImportSaved || !again[0].HoldActive {
		t.Errorf("nach dem Ausfall %+v", again)
	}
	if _, err := service.Import(ctx, f.actor(f.tenant), application.ECheckImportRequest{Rows: make([]application.ECheckImportRow, 26)}); !errors.Is(err, domain.ErrImportSize) {
		t.Errorf("zu viele Zeilen: %v", err)
	}
}
