package application

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/infrastructure/references"
)

var testActor = Actor{TenantID: uuid.New(), UserID: uuid.New(), Authorization: "Bearer test"}

// inventoryStub bildet Inventar- und Crew-Dienst über HTTP nach.
type inventoryStub struct {
	client *references.Client

	mu       sync.Mutex
	quantity int
	// mode: "" erreichbar, "down" Fehler 502, "slow" keine Antwort, "lost" führt aus, aber die Antwort geht verloren.
	mode   string
	placed map[string]map[string]any
	puts   int
}

func (s *inventoryStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(status int, data any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "error": nil})
	}
	// Lesen bleibt möglich, damit der Ausfall genau die Sperre trifft.
	if r.Method != http.MethodGet && s.mode == "down" {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if r.Method != http.MethodGet && s.mode == "slow" {
		s.mu.Unlock()
		_, _ = io.Copy(io.Discard, r.Body) // erst danach bemerkt der Server den Verbindungsabbruch
		<-r.Context().Done()
		s.mu.Lock()
		return
	}
	if r.Header.Get("Authorization") != testActor.Authorization {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) == 3 { // Geräteliste mit held=true
		rows := []any{}
		for id, holds := range s.byDevice() {
			rows = append(rows, map[string]any{"id": id, "holds": holds})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows, "meta": map[string]any{"total": len(rows)}})
		return
	}
	if len(parts) == 4 {
		reply(200, map[string]any{"id": parts[3], "tenant_id": testActor.TenantID, "quantity_total": s.quantity})
		return
	}
	switch r.Method {
	case http.MethodPut:
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["reference_id"], body["equipment_id"] = parts[5], parts[3]
		s.placed[parts[5]], s.puts = body, s.puts+1
		if s.mode == "lost" {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		reply(200, body)
	case http.MethodDelete:
		delete(s.placed, parts[5])
		w.WriteHeader(http.StatusNoContent)
	default:
		list := []any{}
		for _, hold := range s.placed {
			list = append(list, hold)
		}
		reply(200, list)
	}
}

func (s *inventoryStub) byDevice() map[any][]any {
	devices := map[any][]any{}
	for _, hold := range s.placed {
		devices[hold["equipment_id"]] = append(devices[hold["equipment_id"]], hold)
	}
	return devices
}

func (s *inventoryStub) set(mode string, quantity int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode, s.quantity = mode, quantity
}

func (s *inventoryStub) hold(id uuid.UUID) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.placed[id.String()]
}

func newInventory(t *testing.T) *inventoryStub {
	t.Helper()
	stub := &inventoryStub{quantity: 1, placed: map[string]map[string]any{}}
	server := httptest.NewServer(stub)
	t.Cleanup(server.Close)
	stub.client = references.NewClient(server.URL, server.URL)
	return stub
}

func (s *inventoryStub) holds(repo domain.HoldRepository) *HoldService {
	service := NewHoldService(s.client, repo, zerolog.Nop())
	service.timeout = 300 * time.Millisecond
	return service
}

// fakeHolds leitet die Sperrgründe aus den gespeicherten Vorgängen ab.
type fakeHolds struct {
	tasks   *fakeTasks
	echecks *fakeEChecks
	older   *domain.EquipmentLock // Sperre einer früheren Prüfung
}

func (f *fakeHolds) List(context.Context, uuid.UUID, *uuid.UUID) ([]domain.EquipmentLock, error) {
	locks := []domain.EquipmentLock{}
	add := func(lock domain.EquipmentLock) {
		if lock.Needed || lock.Active {
			locks = append(locks, lock)
		}
	}
	if f.tasks != nil && f.tasks.item != nil {
		add(saved(f.tasks.item.Lock()))
	}
	if f.echecks != nil && f.echecks.saved != nil {
		add(saved(f.echecks.saved.Lock()))
	}
	if f.older != nil {
		add(*f.older)
	}
	return locks, nil
}

func saved(lock domain.EquipmentLock) domain.EquipmentLock {
	lock.Saved = true
	return lock
}

func (f *fakeHolds) Find(ctx context.Context, tenantID, referenceID uuid.UUID) (*domain.EquipmentLock, error) {
	locks, _ := f.List(ctx, tenantID, nil)
	for _, lock := range locks {
		if lock.ReferenceID == referenceID {
			return &lock, nil
		}
	}
	return nil, domain.ErrHoldNotFound
}

func (f *fakeHolds) SetActive(_ context.Context, _ uuid.UUID, lock domain.EquipmentLock) error {
	switch {
	case f.older != nil && f.older.ReferenceID == lock.ReferenceID:
		*f.older = lock
	case f.tasks != nil && f.tasks.item != nil && f.tasks.item.ID == lock.ReferenceID:
		f.tasks.item.HoldActive, f.tasks.item.HoldQuantity = lock.Active, lock.Quantity
	}
	return nil
}

func newECheckFlow(t *testing.T) (*inventoryStub, *fakeEChecks, *fakeHolds, *ECheckService) {
	inventory, repo := newInventory(t), &fakeEChecks{}
	holds := &fakeHolds{echecks: repo}
	return inventory, repo, holds, NewECheckService(repo, inventory.holds(holds), inventory.client, testCalendar(t), zerolog.Nop())
}

func echeckRequest(visual bool) CreateECheckRequest {
	return CreateECheckRequest{
		ID: ptr(uuid.New()), EquipmentID: uuid.New(), CheckDate: "2026-04-11", PerformedBy: "Prüfer Test", TestStandard: "vde_0701",
		VisualInspectionOK: &visual, FunctionalTestOK: ptr(true), InsulationResistance: ptr(20.0), Notes: "Gehäuse",
	}
}

func TestFailedECheckIsNotSavedWithoutHoldAndCanBeRepeated(t *testing.T) {
	for _, mode := range []string{"down", "slow", "lost"} {
		t.Run(mode, func(t *testing.T) {
			inventory, repo, _, service := newECheckFlow(t)
			inventory.set(mode, 3)
			request := echeckRequest(false)
			if _, err := service.Create(context.Background(), testActor, request); !errors.Is(err, domain.ErrInventoryUnavailable) || repo.saved != nil {
				t.Fatalf("gespeichert ohne Sperre: %v %+v", err, repo.saved)
			}
			inventory.set("", 3)
			request.HoldQuantity = ptr(2)
			for range 2 { // auch die Wiederholung eines gespeicherten Auftrags ändert nichts
				record, err := service.Create(context.Background(), testActor, request)
				if err != nil || record.ID != *request.ID || !record.HoldActive || record.HoldQuantity != 2 {
					t.Fatalf("Wiederholung %+v, %v", record, err)
				}
			}
			hold := inventory.hold(*request.ID)
			if len(inventory.placed) != 1 || hold["source"] != "echeck" || hold["quantity"] != 2.0 || hold["reason"] != "E-Check nicht bestanden: Gehäuse" {
				t.Errorf("Sperren %+v", inventory.placed)
			}
			request.Notes = "anderes"
			if _, err := service.Create(context.Background(), testActor, request); !errors.Is(err, domain.ErrAlreadySaved) {
				t.Errorf("gleiche ID, andere Angaben: %v", err)
			}
		})
	}
}

func TestHoldStaysWhenSavingFails(t *testing.T) {
	inventory, repo, _, service := newECheckFlow(t)
	repo.saveErr = errors.New("db weg")
	request := echeckRequest(false)
	if _, err := service.Create(context.Background(), testActor, request); !errors.Is(err, domain.ErrSaveAfterHold) || inventory.hold(*request.ID) == nil {
		t.Fatalf("Sperre nach Speicherfehler: %v", err)
	}
	// Der zweite Versuch lautet nach Korrektur „Bestanden“ und räumt die eigene Sperre auf.
	repo.saveErr = nil
	request.VisualInspectionOK = ptr(true)
	if _, err := service.Create(context.Background(), testActor, request); err != nil || inventory.hold(*request.ID) != nil {
		t.Errorf("Sperre bleibt stehen: %v", err)
	}
}

func TestPassedECheckReleasesOnlySingleArticles(t *testing.T) {
	inventory, _, holds, service := newECheckFlow(t)
	request := echeckRequest(true)
	older, repair := uuid.New(), uuid.New()
	fill := func() {
		inventory.placed[older.String()], inventory.placed[repair.String()] = map[string]any{}, map[string]any{}
		holds.older = &domain.EquipmentLock{EquipmentID: request.EquipmentID, ReferenceID: older, Reason: domain.LockFailedECheck, Active: true, Quantity: 1}
	}

	fill()
	inventory.set("", 5)
	if _, err := service.Create(context.Background(), testActor, request); err != nil || !holds.older.Active {
		t.Errorf("Mengenartikel: %v %+v", err, holds.older)
	}
	inventory.set("down", 1)
	request.ID = nil
	if _, err := service.Create(context.Background(), testActor, request); err != nil || !holds.older.Active {
		t.Errorf("Ausfall beim Aufheben: %v %+v", err, holds.older)
	}
	inventory.set("", 1)
	if _, err := service.Create(context.Background(), testActor, request); err != nil || holds.older.Active {
		t.Errorf("Einzelstück: %v %+v", err, holds.older)
	}
	if inventory.hold(older) != nil || inventory.hold(repair) == nil {
		t.Errorf("Sperren %+v", inventory.placed)
	}
}

func TestConditionalECheckNeitherLocksNorReleases(t *testing.T) {
	inventory, repo, holds, service := newECheckFlow(t)
	holds.older = &domain.EquipmentLock{ReferenceID: uuid.New(), Reason: domain.LockFailedECheck, Active: true, Quantity: 1}
	request := echeckRequest(true)
	request.Result = domain.ResultConditional
	if _, err := service.Create(context.Background(), testActor, request); err != nil || repo.saved.HoldActive || inventory.puts != 0 || !holds.older.Active {
		t.Errorf("bedingt bestanden: %v %+v", err, repo.saved)
	}
}

func TestRepairHoldLifecycle(t *testing.T) {
	inventory, tasks := newInventory(t), &fakeTasks{}
	holds := inventory.holds(&fakeHolds{tasks: tasks})
	service := NewTaskService(tasks, &fakeSchedules{}, nil, holds, inventory.client, inventory.client, testCalendar(t), zerolog.Nop())
	ctx := context.Background()
	request := CreateTaskRequest{ID: ptr(uuid.New()), EquipmentID: uuid.New(), TaskType: domain.TaskTypeRepair, Title: "Netzteil", HoldQuantity: ptr(9)}

	inventory.set("", 4)
	if _, err := service.Create(ctx, testActor, request); !errors.Is(err, domain.ErrHoldQuantity) || tasks.item != nil {
		t.Fatalf("zu große Menge: %v", err)
	}
	request.HoldQuantity = nil
	inventory.set("down", 4)
	if _, err := service.Create(ctx, testActor, request); !errors.Is(err, domain.ErrInventoryUnavailable) || tasks.item != nil {
		t.Fatalf("ohne Sperre gespeichert: %v", err)
	}
	inventory.set("", 4)
	task, err := service.Create(ctx, testActor, request)
	if err != nil || !task.HoldActive || task.HoldQuantity != 4 || inventory.hold(task.ID)["reason"] != "Reparatur: Netzteil" {
		t.Fatalf("Reparatur %+v, %v", task, err)
	}

	// Bearbeiten sperrt nicht erneut, Löschen ist bis zum Aufheben nicht möglich.
	if _, err := service.Update(ctx, task.ID, testActor, UpdateTaskRequest{Title: ptr("Netzteil defekt")}); err != nil || inventory.puts != 1 {
		t.Errorf("Bearbeiten: %v, %d Aufrufe", err, inventory.puts)
	}
	if err := service.Delete(ctx, task.ID, testActor); !errors.Is(err, domain.ErrHoldActive) {
		t.Errorf("Löschen mit Sperre: %v", err)
	}

	inventory.set("down", 4)
	cancelled, err := service.Update(ctx, task.ID, testActor, UpdateTaskRequest{Status: ptr(domain.TaskCancelled)})
	if err != nil || cancelled.Status != domain.TaskCancelled || !cancelled.HoldActive {
		t.Fatalf("Abbruch bei Ausfall %+v, %v", cancelled, err)
	}
	if _, err := holds.Device(ctx, testActor, task.EquipmentID); err != nil {
		t.Errorf("Lesen bei Schreibausfall: %v", err)
	}
	if err := holds.Release(ctx, testActor, task.ID, nil); !errors.Is(err, domain.ErrReleaseFailed) {
		t.Errorf("Aufheben bei Ausfall: %v", err)
	}
	inventory.set("", 4)
	if err := holds.Release(ctx, testActor, task.ID, nil); err != nil || tasks.item.HoldActive || inventory.hold(task.ID) != nil {
		t.Errorf("Aufheben: %v %+v", err, tasks.item)
	}

	// Wieder öffnen sperrt vor dem Speichern, Abschließen hebt auf.
	reopen := UpdateTaskRequest{Status: ptr(domain.TaskPending)}
	inventory.set("slow", 4)
	if _, err := service.Update(ctx, task.ID, testActor, reopen); !errors.Is(err, domain.ErrInventoryUnavailable) || tasks.item.IsOpen() {
		t.Errorf("Öffnen bei Ausfall: %v", err)
	}
	inventory.set("", 4)
	if opened, err := service.Update(ctx, task.ID, testActor, reopen); err != nil || !opened.HoldActive || inventory.hold(task.ID) == nil {
		t.Errorf("Öffnen: %v %+v", err, opened)
	}
	if done, err := service.Complete(ctx, task.ID, testActor, CompleteTaskRequest{}); err != nil || done.HoldActive || inventory.hold(task.ID) != nil {
		t.Errorf("Abschließen: %v %+v", err, done)
	}
}

func TestExistingRepairIsLockedOnRequestOnly(t *testing.T) {
	inventory, tasks := newInventory(t), &fakeTasks{item: openTask()}
	tasks.item.TaskType = domain.TaskTypeRepair
	holds := inventory.holds(&fakeHolds{tasks: tasks})
	ctx, id := context.Background(), tasks.item.ID
	device := func() []domain.EquipmentLock {
		t.Helper()
		locks, err := holds.Device(ctx, testActor, tasks.item.EquipmentID)
		if err != nil {
			t.Fatal(err)
		}
		return locks
	}
	if locks := device(); len(locks) != 1 || !locks[0].Needed || locks[0].Active {
		t.Errorf("Altbestand %+v", locks)
	}
	if err := holds.Release(ctx, testActor, id, nil); !errors.Is(err, domain.ErrHoldNeeded) {
		t.Errorf("Aufheben während der Reparatur: %v", err)
	}
	for range 2 {
		if lock, err := holds.Set(ctx, testActor, id, nil); err != nil || !lock.Active || !tasks.item.HoldActive {
			t.Fatalf("Sperren %+v, %v", lock, err)
		}
	}
	orphan := uuid.New()
	inventory.placed[orphan.String()] = map[string]any{"equipment_id": uuid.New(), "reference_id": orphan, "source": "echeck", "quantity": 1, "reason": "E-Check nicht bestanden"}
	inventory.placed["fremd"] = map[string]any{"equipment_id": uuid.New(), "reference_id": uuid.New(), "source": "sonstige", "quantity": 1}
	if locks := device(); len(locks) != 2 || !locks[0].Active || locks[1].ReferenceID != orphan || locks[1].Needed || locks[1].Saved {
		t.Errorf("Sperren %+v", locks)
	}
	if locks, verified, err := holds.All(ctx, testActor); err != nil || !verified || len(locks) != 2 {
		t.Errorf("Übersicht %+v, %v, %v", locks, verified, err)
	}
	if err := holds.Release(ctx, testActor, orphan, &tasks.item.EquipmentID); err != nil || inventory.hold(orphan) != nil {
		t.Errorf("Sperre ohne Vorgang: %v", err)
	}

	// Im Inventar direkt aufgehoben: Der eigene Stand folgt, der Grund bleibt sichtbar.
	delete(inventory.placed, id.String())
	if locks := device(); len(locks) != 1 || locks[0].Active || !locks[0].Needed || tasks.item.HoldActive || tasks.item.HoldQuantity != 0 {
		t.Errorf("nach direktem Aufheben %+v, Aufgabe %+v", locks, tasks.item)
	}
}
