package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

type fakeSchedules struct {
	domain.ScheduleRepository
	item    *domain.MaintenanceSchedule
	batches []int
	runs    chan string
	runErr  error
}

func (f *fakeSchedules) Create(_ context.Context, s *domain.MaintenanceSchedule) error {
	f.item = s
	return nil
}
func (f *fakeSchedules) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.MaintenanceSchedule, error) {
	if f.item == nil || f.item.ID != id || f.item.TenantID != tenantID {
		return nil, domain.ErrScheduleNotFound
	}
	return f.item, nil
}
func (f *fakeSchedules) Modify(_ context.Context, _, _ uuid.UUID, change func(*domain.MaintenanceSchedule) error) (*domain.MaintenanceSchedule, error) {
	return f.item, change(f.item)
}
func (f *fakeSchedules) CreateDueTasks(_ context.Context, today string, _ int) (int, error) {
	if f.runs != nil {
		f.runs <- today
	}
	if len(f.batches) == 0 {
		return 0, f.runErr
	}
	next := f.batches[0]
	f.batches = f.batches[1:]
	return next, nil
}

type fakeTasks struct {
	domain.TaskRepository
	item    *domain.MaintenanceTask
	change  domain.TaskChange
	saveErr error
}

func (f *fakeTasks) Create(_ context.Context, t *domain.MaintenanceTask, log domain.MaintenanceLog) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.item, f.change = t, domain.TaskChange{Log: log}
	return nil
}
func (f *fakeTasks) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.MaintenanceTask, error) {
	if f.item == nil || f.item.ID != id || f.item.TenantID != tenantID {
		return nil, domain.ErrTaskNotFound
	}
	copied := *f.item
	return &copied, nil
}
func (f *fakeTasks) Modify(_ context.Context, _, _ uuid.UUID, change func(*domain.MaintenanceTask) (domain.TaskChange, error)) (*domain.MaintenanceTask, error) {
	copied := *f.item
	result, err := change(&copied)
	if err != nil {
		return nil, err
	}
	f.item, f.change = &copied, result
	return f.item, nil
}

type fakeEChecks struct {
	domain.ECheckRepository
	saved   *domain.ECheckRecord
	saveErr error
}

func (f *fakeEChecks) Create(_ context.Context, r *domain.ECheckRecord) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = r
	return nil
}
func (f *fakeEChecks) ListByEquipment(_ context.Context, equipment, _ uuid.UUID) ([]*domain.ECheckRecord, error) {
	if f.saved == nil || f.saved.EquipmentID != equipment {
		return nil, nil
	}
	return []*domain.ECheckRecord{f.saved}, nil
}
func (f *fakeEChecks) Find(_ context.Context, id, _ uuid.UUID) (*domain.ECheckRecord, error) {
	if f.saved == nil || f.saved.ID != id {
		return nil, nil
	}
	return f.saved, nil
}

// Kurz vor Mitternacht UTC ist am Betriebsort bereits der 11. April.
func testCalendar(t *testing.T) Calendar {
	t.Helper()
	calendar, err := NewCalendar("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	calendar.now = func() time.Time { return time.Date(2026, 4, 10, 22, 30, 0, 0, time.UTC) }
	return calendar
}

func ptr[T any](value T) *T { return &value }

func TestCalendarUsesBusinessDay(t *testing.T) {
	if today := testCalendar(t).Today(); today != "2026-04-11" {
		t.Errorf("today = %s", today)
	}
}

func TestScheduleCreateDefaultsAndUpdate(t *testing.T) {
	repo := &fakeSchedules{}
	service := NewScheduleService(repo, newInventory(t).client, testCalendar(t), zerolog.Nop())
	ctx, tenant := context.Background(), testActor.TenantID

	plan, err := service.Create(ctx, testActor, CreateScheduleRequest{EquipmentID: uuid.New(), Name: "Quartal", IntervalDays: ptr(90)})
	if err != nil {
		t.Fatal(err)
	}
	if plan.NextDueAt != "2026-07-10" || !plan.IsActive {
		t.Errorf("Plan %+v", plan)
	}
	if _, err := service.Create(ctx, testActor, CreateScheduleRequest{EquipmentID: uuid.New(), Name: "x", IntervalDays: ptr(0)}); !errors.Is(err, domain.ErrInvalidInterval) {
		t.Errorf("Intervall 0: %v", err)
	}

	if _, err := service.Update(ctx, plan.ID, tenant, UpdateScheduleRequest{IsActive: ptr(false), Checklist: ptr([]string{"Lüfter"})}); err != nil {
		t.Fatal(err)
	}
	if repo.item.IsActive || len(repo.item.Checklist) != 1 || repo.item.Name != "Quartal" {
		t.Errorf("nach Änderung %+v", repo.item)
	}
	if _, err := service.Update(ctx, plan.ID, tenant, UpdateScheduleRequest{UpdatedAt: ptr(time.Unix(5, 0))}); !errors.Is(err, domain.ErrStale) {
		t.Errorf("veralteter Stand: %v", err)
	}
}

func TestDueTaskRunRepeatsUntilBatchIsShort(t *testing.T) {
	repo := &fakeSchedules{batches: []int{dueTaskBatch, dueTaskBatch, 3}}
	created, err := NewScheduleService(repo, newInventory(t).client, testCalendar(t), zerolog.Nop()).CreateDueTasks(context.Background())
	if err != nil || created != 2*dueTaskBatch+3 {
		t.Errorf("created %d, %v", created, err)
	}
}

func TestRunDueTasksStartsAtOnceSurvivesErrorsAndStops(t *testing.T) {
	repo := &fakeSchedules{runs: make(chan string), runErr: errors.New("db weg")}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		NewScheduleService(repo, newInventory(t).client, testCalendar(t), zerolog.Nop()).RunDueTasks(ctx, time.Millisecond)
	}()
	for range 2 {
		select {
		case today := <-repo.runs:
			if today != "2026-04-11" {
				t.Errorf("today = %s", today)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("kein Durchlauf")
		}
	}
	cancel()
	for {
		select {
		case <-repo.runs: // ein bereits begonnener Durchlauf darf noch enden
		case <-done:
			return
		case <-time.After(5 * time.Second):
			t.Fatal("Lauf endet nicht")
		}
	}
}

func newTaskService(t *testing.T, tasks *fakeTasks, schedules *fakeSchedules) *TaskService {
	inventory := newInventory(t)
	return NewTaskService(tasks, schedules, nil, inventory.holds(&fakeHolds{tasks: tasks}), inventory.client, inventory.client, testCalendar(t), zerolog.Nop())
}

func TestTaskCreateChecksSchedule(t *testing.T) {
	tenant, equipment := testActor.TenantID, uuid.New()
	plan := &domain.MaintenanceSchedule{ID: uuid.New(), TenantID: tenant, EquipmentID: equipment}
	tasks := &fakeTasks{}
	service := newTaskService(t, tasks, &fakeSchedules{item: plan})
	ctx := context.Background()

	request := CreateTaskRequest{EquipmentID: equipment, ScheduleID: &plan.ID, Title: "Wartung"}
	task, err := service.Create(ctx, testActor, request)
	if err != nil {
		t.Fatal(err)
	}
	if task.TaskType != domain.TaskTypeMaintenance || task.Priority != "medium" || tasks.change.Log.Action != "created" {
		t.Errorf("Aufgabe %+v, Verlauf %+v", task, tasks.change.Log)
	}
	if _, err := service.Create(ctx, Actor{TenantID: uuid.New()}, request); !errors.Is(err, domain.ErrScheduleMismatch) {
		t.Errorf("fremder Mandant: %v", err)
	}
	request.EquipmentID = uuid.New()
	if _, err := service.Create(ctx, testActor, request); !errors.Is(err, domain.ErrScheduleMismatch) {
		t.Errorf("anderes Gerät: %v", err)
	}
}

func openTask() *domain.MaintenanceTask {
	return &domain.MaintenanceTask{
		ID: uuid.New(), TenantID: testActor.TenantID, EquipmentID: uuid.New(), Title: "Filter tauschen",
		TaskType: "maintenance", Status: "in_progress", Priority: "medium", AssignedTo: ptr(uuid.New()),
		ScheduleDueOn: "2026-04-01", UpdatedAt: time.Unix(100, 0),
	}
}

func TestTaskUpdate(t *testing.T) {
	tasks := &fakeTasks{item: openTask()}
	service := newTaskService(t, tasks, &fakeSchedules{})
	update := func(body string) error {
		t.Helper()
		var request UpdateTaskRequest
		if err := json.Unmarshal([]byte(body), &request); err != nil {
			t.Fatal(err)
		}
		_, err := service.Update(context.Background(), tasks.item.ID, testActor, request)
		return err
	}

	if err := update(`{"title":"Neu"}`); err != nil || tasks.item.AssignedTo == nil {
		t.Errorf("Zuweisung ging verloren: %v", err)
	}
	if err := update(`{"assigned_to":null}`); err != nil || tasks.item.AssignedTo != nil {
		t.Errorf("Zuweisung nicht entfernt: %v", err)
	}
	if err := update(`{"status":"completed"}`); !errors.Is(err, domain.ErrUseComplete) {
		t.Errorf("Abschluss über Update: %v", err)
	}
	if err := update(`{"title":"x","updated_at":"2020-01-01T00:00:00Z"}`); !errors.Is(err, domain.ErrStale) {
		t.Errorf("veralteter Stand: %v", err)
	}
	if err := update(`{"status":"cancelled","reason":" Gerät verkauft "}`); err != nil {
		t.Fatal(err)
	}
	if log := tasks.change.Log; log.Action != "cancelled" || log.Notes != "Gerät verkauft" {
		t.Errorf("Verlauf %+v", log)
	}
	plan := &domain.MaintenanceSchedule{IntervalDays: 30, NextDueAt: "2026-04-01"}
	tasks.change.Schedule(plan)
	if plan.NextDueAt != "2026-05-01" || plan.LastPerformedAt != nil {
		t.Errorf("Plan nach Abbruch %+v", plan)
	}
	if err := update(`{"title":"y"}`); !errors.Is(err, domain.ErrTaskClosed) {
		t.Errorf("Bearbeiten nach Abbruch: %v", err)
	}
	if err := update(`{"status":"pending"}`); err != nil || tasks.change.Log.Action != "reopened" {
		t.Errorf("Wieder öffnen: %v %+v", err, tasks.change.Log)
	}
}

func TestTaskCompleteStoresEverythingAndAdvancesPlan(t *testing.T) {
	tasks := &fakeTasks{item: openTask()}
	tasks.item.Checklist = []domain.ChecklistItem{{Text: "Filter"}}
	service := newTaskService(t, tasks, &fakeSchedules{})
	complete := func(request CompleteTaskRequest) error {
		_, err := service.Complete(context.Background(), tasks.item.ID, testActor, request)
		return err
	}
	if err := complete(CompleteTaskRequest{}); !errors.Is(err, domain.ErrOpenChecklist) {
		t.Errorf("offene Checkliste: %v", err)
	}
	err := complete(CompleteTaskRequest{
		Checklist: &[]domain.ChecklistItem{{Text: "Filter", Done: true}}, CompletionNotes: "Erledigt", Cost: ptr(int64(5_000_000_000)),
	})
	if err != nil {
		t.Fatal(err)
	}
	item := tasks.item
	if item.Status != "completed" || item.CompletedAt == nil || item.Cost != 5_000_000_000 || !item.Checklist[0].Done || item.CompletionNotes != "Erledigt" {
		t.Errorf("Aufgabe %+v", item)
	}
	plan := &domain.MaintenanceSchedule{IntervalDays: 30, NextDueAt: "2026-04-01"}
	tasks.change.Schedule(plan)
	if plan.NextDueAt != "2026-05-11" || plan.LastPerformedAt == nil {
		t.Errorf("Plan %+v", plan)
	}
	if err := complete(CompleteTaskRequest{}); !errors.Is(err, domain.ErrTaskAlreadyCompleted) {
		t.Errorf("zweiter Abschluss: %v", err)
	}
}

func TestECheckCreate(t *testing.T) {
	repo := &fakeEChecks{}
	inventory := newInventory(t)
	service := NewECheckService(repo, inventory.holds(&fakeHolds{echecks: repo}), inventory.client, testCalendar(t), zerolog.Nop())
	ctx := context.Background()
	request := CreateECheckRequest{
		EquipmentID: uuid.New(), CheckDate: "2026-04-11", PerformedBy: "Prüfer Test", TestStandard: "vde_0701",
		VisualInspectionOK: ptr(false), FunctionalTestOK: ptr(true), InsulationResistance: ptr(5.0),
	}

	request.Result = "passed"
	if _, err := service.Create(ctx, testActor, request); !errors.Is(err, domain.ErrResultTooLenient) || repo.saved != nil {
		t.Fatalf("fehlgeschlagene Sichtprüfung als bestanden: %v", err)
	}
	request.Result = "failed"
	if _, err := service.Create(ctx, testActor, request); err != nil {
		t.Fatal(err)
	}
	saved := repo.saved
	if saved.Result != "failed" || *saved.VisualInspectionOK || !*saved.FunctionalTestOK || saved.TestStandard != "vde_0701" || *saved.CreatedBy != testActor.UserID {
		t.Errorf("gespeichert %+v", saved)
	}
}
