package postgres

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

func ptr[T any](value T) *T { return &value }

// remote steht für Inventar und Crew; down simuliert den Ausfall.
type remote struct {
	domain.Inventory
	down   bool
	placed map[uuid.UUID]domain.Hold
}

func (r *remote) Equipment(_ context.Context, _ string, _, id uuid.UUID) (*domain.Equipment, error) {
	return &domain.Equipment{ID: id, Quantity: 1}, nil
}
func (r *remote) PlaceHold(_ context.Context, _ string, hold domain.Hold) error {
	if r.down {
		return domain.ErrInventoryUnavailable
	}
	r.placed[hold.ReferenceID] = hold
	return nil
}
func (r *remote) ListAllHolds(context.Context, string) ([]domain.Hold, error) {
	if r.down {
		return nil, domain.ErrInventoryUnavailable
	}
	return slices.Collect(maps.Values(r.placed)), nil
}
func (r *remote) ReleaseHold(_ context.Context, _ string, _, referenceID uuid.UUID) error {
	if r.down {
		return domain.ErrInventoryUnavailable
	}
	delete(r.placed, referenceID)
	return nil
}
func (r *remote) Member(context.Context, string, uuid.UUID, uuid.UUID) error { return nil }

type fixture struct {
	remote    *remote
	holds     *HoldRepo
	holdsSvc  *application.HoldService
	pool      *pgxpool.Pool
	schedules *ScheduleRepo
	tasks     *TaskRepo
	logs      *LogRepo
	echecks   *ECheckRepo
	calendar  application.Calendar
	tasksSvc  *application.TaskService
	plansSvc  *application.ScheduleService
	tenant    uuid.UUID
	other     uuid.UUID
	user      uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := migratedPool(t)
	calendar, err := application.NewCalendar("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		pool: pool, schedules: NewScheduleRepo(pool), tasks: NewTaskRepo(pool), logs: NewLogRepo(pool), echecks: NewECheckRepo(pool),
		calendar: calendar, tenant: uuid.New(), other: uuid.New(), user: uuid.New(),
	}
	f.remote, f.holds = &remote{placed: map[uuid.UUID]domain.Hold{}}, NewHoldRepo(pool)
	f.holdsSvc = application.NewHoldService(f.remote, f.holds, zerolog.Nop())
	f.tasksSvc = application.NewTaskService(f.tasks, f.schedules, f.logs, f.holdsSvc, f.remote, f.remote, calendar, zerolog.Nop())
	f.plansSvc = application.NewScheduleService(f.schedules, f.remote, calendar, zerolog.Nop())
	return f
}

func (f *fixture) actor(tenant uuid.UUID) application.Actor {
	return application.Actor{TenantID: tenant, UserID: f.user}
}

func (f *fixture) day(offset int) string {
	return f.calendar.Now().AddDate(0, 0, offset).Format("2006-01-02")
}

func (f *fixture) plan(t *testing.T, tenant uuid.UUID, due string) *domain.MaintenanceSchedule {
	t.Helper()
	plan, err := f.plansSvc.Create(context.Background(), f.actor(tenant), application.CreateScheduleRequest{
		EquipmentID: uuid.New(), Name: "Quartalsprüfung", IntervalDays: ptr(90), NextDueAt: due, Checklist: []string{"Lüfter", "Kabel"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func (f *fixture) openTasks(t *testing.T, tenant, plan uuid.UUID) []*domain.MaintenanceTask {
	t.Helper()
	items, _, err := f.tasks.List(context.Background(), tenant, domain.TaskFilter{ScheduleID: &plan, State: "open"})
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestTaskLifecycleAndTenantIsolation(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	created, err := f.tasksSvc.Create(ctx, f.actor(f.tenant), application.CreateTaskRequest{
		EquipmentID: uuid.New(), TaskType: "repair", Title: "Netzteil defekt", Priority: "high", DueDate: "2026-05-01",
		AssignedTo: ptr(uuid.New()), Checklist: []domain.ChecklistItem{{Text: "Sicherung"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	started, err := f.tasksSvc.Update(ctx, created.ID, f.actor(f.tenant), application.UpdateTaskRequest{
		Status: ptr("in_progress"), Notes: ptr("Ersatzteil bestellt"), AssignedTo: application.NullableID{Set: true}, UpdatedAt: &created.UpdatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if started.StartedAt == nil || started.AssignedTo != nil || started.DueDate != "2026-05-01" {
		t.Errorf("gestartet %+v", started)
	}
	if _, err := f.tasksSvc.Update(ctx, created.ID, f.actor(f.tenant), application.UpdateTaskRequest{Title: ptr("x"), UpdatedAt: &created.UpdatedAt}); !errors.Is(err, domain.ErrStale) {
		t.Errorf("veralteter Stand: %v", err)
	}

	for name, call := range map[string]func() error{
		"lesen": func() error { _, err := f.tasks.GetByID(ctx, created.ID, f.other); return err },
		"ändern": func() error {
			_, err := f.tasksSvc.Update(ctx, created.ID, f.actor(f.other), application.UpdateTaskRequest{Title: ptr("x")})
			return err
		},
		"abschließen": func() error {
			_, err := f.tasksSvc.Complete(ctx, created.ID, f.actor(f.other), application.CompleteTaskRequest{CompletionNotes: "x"})
			return err
		},
		"löschen": func() error { return f.tasksSvc.Delete(ctx, created.ID, f.actor(f.other)) },
	} {
		if err := call(); !errors.Is(err, domain.ErrTaskNotFound) {
			t.Errorf("fremder Mandant, %s: %v", name, err)
		}
	}
	if items, total, err := f.tasks.List(ctx, f.other, domain.TaskFilter{}); err != nil || total != 0 || len(items) != 0 {
		t.Errorf("fremde Liste %d %v", total, err)
	}
	if _, total, err := f.logs.ListByTask(ctx, created.ID, f.other, domain.LogFilter{}); err != nil || total != 0 {
		t.Errorf("fremder Verlauf %d %v", total, err)
	}

	const cost = int64(4_000_000_000) // passt nicht mehr in INTEGER
	if _, err := f.tasksSvc.Complete(ctx, created.ID, f.actor(f.tenant), application.CompleteTaskRequest{
		Checklist: &[]domain.ChecklistItem{{Text: "Sicherung", Done: true}}, CompletionNotes: "Netzteil getauscht", Cost: ptr(cost),
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := f.tasks.GetByID(ctx, created.ID, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "completed" || stored.CompletedAt == nil || stored.Cost != cost || !stored.Checklist[0].Done ||
		stored.CompletionNotes != "Netzteil getauscht" || stored.Notes != "Ersatzteil bestellt" {
		t.Errorf("gespeichert %+v", stored)
	}
	logs, total, err := f.logs.ListByTask(ctx, created.ID, f.tenant, domain.LogFilter{})
	if err != nil || total != 3 || logs[0].Action != "completed" || logs[1].Action != "started" || logs[2].Action != "created" {
		t.Errorf("Verlauf %d %v", total, err)
	}
	if err := f.tasksSvc.Delete(ctx, created.ID, f.actor(f.tenant)); err != nil {
		t.Error(err)
	}
}

func TestDueTasksOncePerDueDateAcrossInstances(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	due := f.plan(t, f.tenant, f.day(-3))
	foreign := f.plan(t, f.other, f.day(0))
	future := f.plan(t, f.tenant, f.day(1))
	paused := f.plan(t, f.tenant, f.day(-3))
	if _, err := f.plansSvc.Update(ctx, paused.ID, f.tenant, application.UpdateScheduleRequest{IsActive: ptr(false)}); err != nil {
		t.Fatal(err)
	}

	run := func() int {
		t.Helper()
		var wait sync.WaitGroup
		var mutex sync.Mutex
		total := 0
		for range 8 {
			wait.Add(1)
			go func() {
				defer wait.Done()
				created, err := f.plansSvc.CreateDueTasks(ctx)
				mutex.Lock()
				defer mutex.Unlock()
				if err != nil {
					t.Error(err)
				}
				total += created
			}()
		}
		wait.Wait()
		return total
	}
	if created := run(); created != 2 {
		t.Errorf("erzeugt %d, erwartet 2", created)
	}
	if created := run(); created != 0 {
		t.Errorf("zweiter Lauf erzeugt %d", created)
	}
	if n := len(f.openTasks(t, f.other, foreign.ID)); n != 1 {
		t.Errorf("anderer Mandant: %d Aufgaben", n)
	}
	if n := len(f.openTasks(t, f.tenant, future.ID)) + len(f.openTasks(t, f.tenant, paused.ID)); n != 0 {
		t.Errorf("zukünftig oder pausiert: %d Aufgaben", n)
	}
	open := f.openTasks(t, f.tenant, due.ID)
	if len(open) != 1 {
		t.Fatalf("%d Aufgaben", len(open))
	}
	task := open[0]
	if task.EquipmentID != due.EquipmentID || task.DueDate != f.day(-3) || task.ScheduleDueOn != f.day(-3) || task.TaskType != "maintenance" ||
		len(task.Checklist) != 2 || task.Checklist[0].Text != "Lüfter" || task.Checklist[0].Done {
		t.Errorf("Aufgabe %+v", task)
	}

	if _, err := f.tasksSvc.Complete(ctx, task.ID, f.actor(f.tenant), application.CompleteTaskRequest{CompletionNotes: "erledigt"}); err != nil {
		t.Fatal(err)
	}
	plan, err := f.schedules.GetByID(ctx, due.ID, f.tenant)
	if err != nil || plan.NextDueAt != f.day(90) || plan.LastPerformedAt == nil || time.Since(*plan.LastPerformedAt) > time.Minute {
		t.Errorf("Plan nach Abschluss %+v, %v", plan, err)
	}
	if created := run(); created != 0 {
		t.Errorf("nach Abschluss erzeugt %d", created)
	}
}

func TestCancelledOccurrenceMovesOnAndReopenIsGuarded(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	plan := f.plan(t, f.tenant, f.day(0))
	if _, err := f.plansSvc.CreateDueTasks(ctx); err != nil {
		t.Fatal(err)
	}
	first := f.openTasks(t, f.tenant, plan.ID)[0]
	setStatus := func(status string) error {
		_, err := f.tasksSvc.Update(ctx, first.ID, f.actor(f.tenant), application.UpdateTaskRequest{Status: &status, Reason: "Gerät unterwegs"})
		return err
	}
	if err := setStatus("cancelled"); err != nil {
		t.Fatal(err)
	}
	stored, err := f.schedules.GetByID(ctx, plan.ID, f.tenant)
	if err != nil || stored.NextDueAt != f.day(90) || stored.LastPerformedAt != nil {
		t.Errorf("Plan nach Abbruch %+v, %v", stored, err)
	}
	if _, err := f.plansSvc.Update(ctx, plan.ID, f.tenant, application.UpdateScheduleRequest{NextDueAt: ptr(f.day(0))}); err != nil {
		t.Fatal(err)
	}
	if created, err := f.plansSvc.CreateDueTasks(ctx); err != nil || created != 1 {
		t.Fatalf("erzeugt %d, %v", created, err)
	}
	if err := setStatus("pending"); !errors.Is(err, domain.ErrOccurrenceOpen) {
		t.Errorf("zweite offene Aufgabe: %v", err)
	}
}

func TestScheduleTenantIsolation(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	plan := f.plan(t, f.tenant, f.day(5))
	if _, err := f.schedules.GetByID(ctx, plan.ID, f.other); !errors.Is(err, domain.ErrScheduleNotFound) {
		t.Errorf("lesen: %v", err)
	}
	if _, err := f.plansSvc.Update(ctx, plan.ID, f.other, application.UpdateScheduleRequest{Name: ptr("x")}); !errors.Is(err, domain.ErrScheduleNotFound) {
		t.Errorf("ändern: %v", err)
	}
	if _, total, err := f.schedules.List(ctx, f.other, domain.ScheduleFilter{}); err != nil || total != 0 {
		t.Errorf("Liste: %d %v", total, err)
	}
	items, total, err := f.schedules.List(ctx, f.tenant, domain.ScheduleFilter{Active: ptr(true), EquipmentID: &plan.EquipmentID})
	if err != nil || total != 1 || items[0].NextDueAt != f.day(5) || len(items[0].Checklist) != 2 {
		t.Errorf("eigene Liste: %d %v", total, err)
	}
}

func TestECheckAndDashboard(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	service := application.NewECheckService(f.echecks, f.holdsSvc, f.remote, f.calendar, zerolog.Nop())
	broken, repaired := uuid.New(), uuid.New()
	record := func(tenant, equipment uuid.UUID, day, next string, visual bool) *domain.ECheckRecord {
		t.Helper()
		created, err := service.Create(ctx, f.actor(tenant), application.CreateECheckRequest{
			EquipmentID: equipment, CheckDate: day, NextCheckDate: &next, PerformedBy: "Prüfer Test", TestStandard: "vde_0702",
			VisualInspectionOK: &visual, FunctionalTestOK: ptr(true), ProtectionConductorResistance: ptr(0.5),
			ProtectionConductorLimit: ptr(0.6), LimitReason: "Leitung 25 m", InsulationResistance: ptr(20.0),
		})
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	record(f.tenant, broken, f.day(-400), f.day(-35), true)
	failed := record(f.tenant, broken, f.day(0), f.day(365), false)
	record(f.tenant, repaired, f.day(-800), f.day(-700), false)
	latest := record(f.tenant, repaired, f.day(-401), f.day(-36), true)
	foreign := record(f.other, uuid.New(), f.day(0), f.day(365), false)
	delete(f.remote.placed, foreign.ID) // Das Inventar liefert nur Sperren des angemeldeten Mandanten.
	// Ein unvollständiges Protokoll hebt die Sperre nicht auf.
	if _, err := service.Create(ctx, f.actor(f.tenant), application.CreateECheckRequest{EquipmentID: broken, CheckDate: f.day(0), PerformedBy: "Prüfer Test"}); err != nil {
		t.Fatal(err)
	}

	history, err := f.echecks.ListByEquipment(ctx, repaired, f.tenant)
	if err != nil || len(history) != 2 || history[0].ID != latest.ID {
		t.Fatalf("Historie %+v, %v", history, err)
	}
	stored := history[0]
	if stored.CheckDate != f.day(-401) || *stored.NextCheckDate != f.day(-36) || stored.Result != "passed" || !*stored.VisualInspectionOK ||
		!*stored.FunctionalTestOK || stored.TestStandard != "vde_0702" || *stored.ProtectionConductorLimit != 0.6 || stored.LimitReason != "Leitung 25 m" {
		t.Errorf("gespeichert %+v", stored)
	}
	overdue, err := service.ListOverdue(ctx, f.tenant)
	if err != nil || len(overdue) != 1 || overdue[0].ID != latest.ID {
		t.Errorf("überfällig %+v, %v", overdue, err)
	}
	if _, total, err := service.List(ctx, f.other, domain.ECheckFilter{EquipmentID: &broken}); err != nil || total != 0 {
		t.Errorf("fremde Prüfungen %d %v", total, err)
	}

	repair, err := f.tasksSvc.Create(ctx, f.actor(f.tenant), application.CreateTaskRequest{EquipmentID: repaired, TaskType: "repair", Title: "Gehäuse"})
	if err != nil {
		t.Fatal(err)
	}
	f.plan(t, f.tenant, f.day(-1))
	dashboards := application.NewDashboardService(NewDashboardRepo(f.pool), f.holdsSvc, f.calendar)
	dashboard, err := dashboards.Load(ctx, f.actor(f.tenant))
	if err != nil {
		t.Fatal(err)
	}
	want := domain.DashboardStats{TotalPlans: 1, ActivePlans: 1, PlansDue: 1, TasksOpen: 1, RepairsPending: 1, TestsThisMonth: 2, TestsTotal: 5, TestsOverdue: 1}
	if dashboard.Stats != want {
		t.Errorf("Kennzahlen %+v", dashboard.Stats)
	}
	locks := map[uuid.UUID]domain.EquipmentLock{}
	for _, lock := range dashboard.Locks {
		locks[lock.EquipmentID] = lock
	}
	if len(dashboard.Locks) != 2 || locks[broken].Reason != "failed_echeck" || locks[broken].ReferenceID != failed.ID || !locks[broken].Active ||
		locks[repaired].Reason != "open_repair" || locks[repaired].ReferenceID != repair.ID {
		t.Errorf("Sperren %+v", dashboard.Locks)
	}

	// Die Reparatursperre wird im Inventar selbst aufgehoben: Die Übersicht zieht nach und speichert den Stand.
	delete(f.remote.placed, repair.ID)
	f.remote.down = true
	if stale, err := dashboards.Load(ctx, f.actor(f.tenant)); err != nil || stale.LocksVerified || len(stale.Locks) != 2 {
		t.Errorf("ohne Inventar %+v, %v", stale, err)
	}
	f.remote.down = false
	dashboard, err = dashboards.Load(ctx, f.actor(f.tenant))
	if err != nil || !dashboard.LocksVerified || len(dashboard.Locks) != 2 {
		t.Fatalf("Abgleich %+v, %v", dashboard, err)
	}
	if stored, err := f.tasks.GetByID(ctx, repair.ID, f.tenant); err != nil || stored.HoldActive || !stored.UpdatedAt.Equal(repair.UpdatedAt) {
		t.Errorf("gespeicherter Stand %+v, %v", stored, err)
	}
}
