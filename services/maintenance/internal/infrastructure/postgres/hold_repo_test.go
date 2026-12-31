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

func TestHoldsFollowRepairsAndChecks(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	service := application.NewECheckService(f.echecks, f.holdsSvc, f.remote, f.calendar, zerolog.Nop())
	equipment := uuid.New()
	check := func(id *uuid.UUID, visual bool) (*domain.ECheckRecord, error) {
		return service.Create(ctx, f.actor(f.tenant), application.CreateECheckRequest{
			ID: id, EquipmentID: equipment, CheckDate: f.day(0), PerformedBy: "Prüfer Test", TestStandard: "vde_0702",
			VisualInspectionOK: &visual, FunctionalTestOK: ptr(true), InsulationResistance: ptr(20.1234567),
		})
	}
	locks := func(tenant uuid.UUID) []domain.EquipmentLock {
		t.Helper()
		found, err := f.holds.List(ctx, tenant, &equipment)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	first, err := check(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := check(ptr(uuid.New()), false)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := check(&second.ID, false); err != nil || again.ID != second.ID || !again.HoldActive || again.HoldQuantity != 1 {
		t.Errorf("Wiederholung %+v, %v", again, err)
	}
	if found := locks(f.tenant); len(found) != 2 || !found[0].Needed || !found[1].Needed || len(locks(f.other)) != 0 {
		t.Errorf("Sperren %+v", found)
	}
	if _, err := f.holds.Find(ctx, f.other, first.ID); !errors.Is(err, domain.ErrHoldNotFound) {
		t.Errorf("fremder Mandant: %v", err)
	}
	if err := f.holds.SetActive(ctx, f.other, domain.EquipmentLock{ReferenceID: first.ID, Reason: domain.LockFailedECheck}); err != nil {
		t.Fatal(err)
	}
	if lock, err := f.holds.Find(ctx, f.tenant, first.ID); err != nil || !lock.Active {
		t.Errorf("fremder Mandant hat aufgehoben: %+v, %v", lock, err)
	}

	// Beim Aufheben nicht erreichbar: beide Sperren bleiben sichtbar, danach räumt der nächste Versuch auf.
	f.remote.down = true
	if _, err := check(nil, true); err != nil {
		t.Fatal(err)
	}
	if found := locks(f.tenant); len(found) != 2 || found[0].Needed || !found[0].Active {
		t.Errorf("nach fehlgeschlagenem Aufheben %+v", found)
	}
	f.remote.down = false
	if _, err := check(nil, true); err != nil || len(locks(f.tenant)) != 0 {
		t.Errorf("nach bestandener Prüfung %+v, %v", locks(f.tenant), err)
	}

	id := uuid.New()
	request := application.CreateTaskRequest{ID: &id, EquipmentID: equipment, TaskType: "repair", Title: "Netzteil"}
	repair, err := f.tasksSvc.Create(ctx, f.actor(f.tenant), request)
	if err != nil || !repair.HoldActive {
		t.Fatalf("Reparatur %+v, %v", repair, err)
	}
	if again, err := f.tasksSvc.Create(ctx, f.actor(f.tenant), request); err != nil || again.ID != id || !again.HoldActive {
		t.Errorf("Wiederholung %+v, %v", again, err)
	}
	// Dieselbe ID bei einem anderen Mandanten darf nichts verraten oder überschreiben.
	if _, err := f.tasksSvc.Create(ctx, f.actor(f.other), request); err == nil {
		t.Error("fremde ID angenommen")
	}
	done, err := f.tasksSvc.Complete(ctx, id, f.actor(f.tenant), application.CompleteTaskRequest{})
	if err != nil || done.HoldActive || len(locks(f.tenant)) != 0 {
		t.Errorf("Abschluss %+v, %v", done, err)
	}
	if stored, err := f.tasks.GetByID(ctx, id, f.tenant); err != nil || stored.HoldActive || stored.HoldQuantity != 0 {
		t.Errorf("gespeichert %+v, %v", stored, err)
	}
}
