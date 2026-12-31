package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type taskFixture struct {
	*TaskRepo
	t       *testing.T
	project *domain.Project
}

func newTaskFixture(t *testing.T) *taskFixture {
	repo, project := testProjectDB(t)
	return &taskFixture{TaskRepo: NewTaskRepo(repo.pool), t: t, project: project}
}

func (f *taskFixture) add(title string, change func(*domain.Task), notify *uuid.UUID) *domain.Task {
	f.t.Helper()
	task := &domain.Task{ID: uuid.New(), TenantID: f.project.TenantID, Title: title, Status: domain.TaskOpen, Priority: "normal", CreatedBy: uuid.New(), Revision: 1}
	if change != nil {
		change(task)
	}
	if err := f.Create(context.Background(), task, notify); err != nil {
		f.t.Fatal(err)
	}
	return task
}

func (f *taskFixture) titles(scope domain.TaskScope, filter domain.TaskFilter) []string {
	f.t.Helper()
	filter.Page, filter.PerPage = 1, 50
	tasks, total, err := f.List(context.Background(), scope, filter)
	if err != nil || int(total) != len(tasks) {
		f.t.Fatalf("list: %d %d %v", total, len(tasks), err)
	}
	titles := []string{}
	for _, task := range tasks {
		titles = append(titles, task.Title)
	}
	return titles
}

func dueIn(d time.Duration) func(*domain.Task) {
	at := time.Now().Add(d)
	return func(task *domain.Task) { task.DueAt, task.OverdueAt = &at, &at }
}

func TestTaskScopeAndViews(t *testing.T) {
	f := newTaskFixture(t)
	tenant, me := f.project.TenantID, uuid.New()
	f.add("Mir zugewiesen", func(task *domain.Task) { task.AssigneeID = &me; dueIn(time.Hour)(task) }, nil)
	f.add("Von mir", func(task *domain.Task) { task.CreatedBy = me; task.Priority = "high" }, nil)
	f.add("Im Projekt", func(task *domain.Task) { task.ProjectID = &f.project.ID; dueIn(-time.Hour)(task) }, nil)
	f.add("Privat 100%", nil, nil)
	f.add("Fertig", func(task *domain.Task) {
		task.SetStatus(domain.TaskDone, me, "Ich", time.Now())
		task.AssigneeID = &me
	}, nil)
	f.add("Andere Firma", func(task *domain.Task) { task.TenantID = uuid.New(); task.AssigneeID = &me; task.CreatedBy = me }, nil)

	admin := domain.TaskScope{TenantID: tenant, UserID: uuid.New(), All: true}
	user := domain.TaskScope{TenantID: tenant, UserID: me, Team: true}
	freelancer := domain.TaskScope{TenantID: tenant, UserID: me}
	for _, test := range []struct {
		name   string
		scope  domain.TaskScope
		filter domain.TaskFilter
		want   []string
	}{
		{"admin open", admin, domain.TaskFilter{View: domain.TaskViewOpen}, []string{"Im Projekt", "Mir zugewiesen", "Von mir", "Privat 100%"}},
		{"user open", user, domain.TaskFilter{View: domain.TaskViewOpen}, []string{"Im Projekt", "Mir zugewiesen", "Von mir"}},
		{"user mine", user, domain.TaskFilter{View: domain.TaskViewMine}, []string{"Mir zugewiesen"}},
		{"user overdue", user, domain.TaskFilter{View: domain.TaskViewOverdue}, []string{"Im Projekt"}},
		{"user project", user, domain.TaskFilter{View: domain.TaskViewOpen, ProjectID: &f.project.ID}, []string{"Im Projekt"}},
		{"freelancer open", freelancer, domain.TaskFilter{View: domain.TaskViewOpen}, []string{"Mir zugewiesen"}},
		{"freelancer overdue", freelancer, domain.TaskFilter{View: domain.TaskViewOverdue}, []string{}},
		{"freelancer done", freelancer, domain.TaskFilter{View: domain.TaskViewDone}, []string{"Fertig"}},
		{"search percent", admin, domain.TaskFilter{View: domain.TaskViewOpen, Search: "0%"}, []string{"Privat 100%"}},
		{"search project name", admin, domain.TaskFilter{View: domain.TaskViewOpen, Search: "lock integ"}, []string{"Im Projekt"}},
	} {
		if got := f.titles(test.scope, test.filter); !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, want %v", test.name, got, test.want)
		}
	}
}

func TestTasksDueInPeriod(t *testing.T) {
	f := newTaskFixture(t)
	for title, at := range map[string]string{"Vorabend": "2027-03-27 23:59", "Früh": "2027-03-28 00:00", "Spät": "2027-03-29 23:59", "Danach": "2027-03-30 00:00"} {
		due, err := time.ParseInLocation("2006-01-02 15:04", at, domain.Berlin)
		if err != nil {
			t.Fatal(err)
		}
		f.add(title, func(task *domain.Task) { task.DueAt, task.OverdueAt = &due, &due }, nil)
	}
	f.add("Ohne Termin", nil, nil)
	admin := domain.TaskScope{TenantID: f.project.TenantID, All: true}
	if got := f.titles(admin, domain.TaskFilter{From: "2027-03-28", To: "2027-03-29"}); !slices.Equal(got, []string{"Früh", "Spät"}) {
		t.Errorf("period over the time change: %v", got)
	}
	if got := f.titles(admin, domain.TaskFilter{To: "2027-03-28"}); !slices.Equal(got, []string{"Vorabend", "Früh"}) {
		t.Errorf("open start: %v", got)
	}
}

func TestTaskWritesAreVersionedAndTenantScoped(t *testing.T) {
	f, ctx := newTaskFixture(t), context.Background()
	task := f.add("Aufbau", nil, nil)
	scope := domain.TaskScope{TenantID: task.TenantID, All: true}
	first, err := f.Get(ctx, scope, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	second := *first
	first.Title = "Aufbau Bühne"
	if err := f.Update(ctx, first, nil); err != nil || first.Revision != 2 {
		t.Fatalf("update: %d %v", first.Revision, err)
	}
	if err := f.Update(ctx, &second, nil); !errors.Is(err, domain.ErrTaskChanged) {
		t.Fatalf("stale update: %v", err)
	}
	foreign := uuid.New()
	if _, err := f.Get(ctx, domain.TaskScope{TenantID: foreign, All: true}, task.ID); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	if err := f.Delete(ctx, foreign, task.ID); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("foreign delete: %v", err)
	}
	if _, err := f.ProjectName(ctx, foreign, f.project.ID); !errors.Is(err, domain.ErrTaskProject) {
		t.Fatalf("foreign project: %v", err)
	}
	if err := f.Delete(ctx, task.TenantID, task.ID); err != nil {
		t.Fatal(err)
	}
}

func TestTaskNotificationsAreSentOncePerOccasion(t *testing.T) {
	f, ctx := newTaskFixture(t), context.Background()
	person := uuid.New()
	assign := func(change func(*domain.Task)) func(*domain.Task) {
		return func(task *domain.Task) { task.AssigneeID = &person; change(task) }
	}
	due := f.add("Fällig", assign(dueIn(-time.Minute)), &person)
	f.add("Später", assign(dueIn(time.Hour)), nil)
	f.add("Lange vorbei", assign(dueIn(-72*time.Hour)), nil)
	f.add("Erledigt", assign(func(task *domain.Task) {
		dueIn(-time.Minute)(task)
		task.SetStatus(domain.TaskDone, person, "", time.Now())
	}), nil)

	for range 2 { // a repeated pass must not queue the deadline again
		if err := f.QueueDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := f.Claim(ctx, 10)
	if err != nil || len(batch) != 2 {
		t.Fatalf("claim: %+v %v", batch, err)
	}
	kinds := []string{batch[0].Kind, batch[1].Kind}
	slices.Sort(kinds)
	if !slices.Equal(kinds, []string{"assigned", "due"}) || batch[0].Task.ID != due.ID || batch[1].Task.ID != due.ID || batch[0].UserID != person {
		t.Fatalf("batch: %+v", batch)
	}
	if again, err := f.Claim(ctx, 10); err != nil || len(again) != 0 {
		t.Fatalf("claimed twice: %+v %v", again, err)
	}
	if err := f.MarkSent(ctx, batch[0].ID); err != nil {
		t.Fatal(err)
	}
	// The failed message comes back later with the same id.
	if _, err := f.pool.Exec(ctx, `UPDATE task_notifications SET next_attempt_at=NOW()`); err != nil {
		t.Fatal(err)
	}
	retry, err := f.Claim(ctx, 10)
	if err != nil || len(retry) != 1 || retry[0].ID != batch[1].ID {
		t.Fatalf("retry: %+v %v", retry, err)
	}
	// A new deadline is a new occasion.
	task, err := f.Get(ctx, domain.TaskScope{TenantID: due.TenantID, All: true}, due.ID)
	if err != nil {
		t.Fatal(err)
	}
	dueIn(-time.Second)(task)
	if err := f.Update(ctx, task, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.QueueDue(ctx); err != nil {
		t.Fatal(err)
	}
	if moved, err := f.Claim(ctx, 10); err != nil || len(moved) != 1 || moved[0].Kind != "due" {
		t.Fatalf("moved deadline: %+v %v", moved, err)
	}
}

func TestTaskNotificationIsDroppedWhenHandedOn(t *testing.T) {
	f, ctx := newTaskFixture(t), context.Background()
	first, second := uuid.New(), uuid.New()
	task := f.add("Transport", func(task *domain.Task) { task.AssigneeID = &first }, &first)
	task.AssigneeID = &second
	if err := f.Update(ctx, task, &second); err != nil {
		t.Fatal(err)
	}
	batch, err := f.Claim(ctx, 10)
	if err != nil || len(batch) != 1 || batch[0].UserID != second {
		t.Fatalf("batch: %+v %v", batch, err)
	}
}
