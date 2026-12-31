package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTaskDeadlinesAreLocalTime(t *testing.T) {
	for _, test := range []struct{ date, clock, due, overdue string }{
		{"2026-01-15", "14:30", "2026-01-15T13:30:00Z", "2026-01-15T13:30:00Z"},
		{"2026-07-15", "14:30", "2026-07-15T12:30:00Z", "2026-07-15T12:30:00Z"},
		// The day of the clock change has 23 hours.
		{"2026-03-29", "", "2026-03-28T23:00:00Z", "2026-03-29T22:00:00Z"},
		{"2026-07-15", "00:00", "2026-07-14T22:00:00Z", "2026-07-14T22:00:00Z"},
	} {
		task := &Task{}
		if err := task.SetDue(test.date, test.clock); err != nil {
			t.Fatal(err)
		}
		if got := task.DueAt.UTC().Format(time.RFC3339); got != test.due {
			t.Errorf("%s %s due: %s", test.date, test.clock, got)
		}
		if got := task.OverdueAt.UTC().Format(time.RFC3339); got != test.overdue {
			t.Errorf("%s %s overdue: %s", test.date, test.clock, got)
		}
		if task.Present(TaskActor{}, *task.DueAt); task.DueDate != test.date || task.DueTime != test.clock {
			t.Errorf("round trip: %q %q", task.DueDate, task.DueTime)
		}
	}
	for _, bad := range [][2]string{{"15.01.2026", ""}, {"2026-02-30", ""}, {"2026-01-15", "25:00"}, {"", "10:00"}, {"0001-01-01", ""}} {
		if err := (&Task{}).SetDue(bad[0], bad[1]); !errors.Is(err, ErrTaskDue) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func TestTaskIsOverdueOnlyAfterTheDeadline(t *testing.T) {
	task := &Task{Status: TaskOpen}
	if err := task.SetDue("2026-07-15", ""); err != nil {
		t.Fatal(err)
	}
	evening := time.Date(2026, 7, 15, 23, 59, 0, 0, Berlin)
	if task.Present(TaskActor{}, evening).Overdue {
		t.Error("overdue on the due day")
	}
	if !task.Present(TaskActor{}, evening.Add(time.Minute)).Overdue {
		t.Error("not overdue on the next day")
	}
	task.Status = TaskDone
	if task.Present(TaskActor{}, evening.AddDate(0, 0, 5)).Overdue {
		t.Error("finished task is overdue")
	}
}

func TestTaskPermissions(t *testing.T) {
	tenant, me, other, project := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mine := Task{TenantID: tenant, CreatedBy: other, AssigneeID: &me}
	created := Task{TenantID: tenant, CreatedBy: me, AssigneeID: &other}
	inProject := Task{TenantID: tenant, CreatedBy: other, ProjectID: &project}
	private := Task{TenantID: tenant, CreatedBy: other}
	foreign := Task{TenantID: uuid.New(), CreatedBy: me, AssigneeID: &me}
	type rights struct{ see, edit, remove, start, finish bool }
	all, none := rights{true, true, true, true, true}, rights{}
	for _, test := range []struct {
		name string
		role string
		task Task
		want rights
	}{
		{"admin private", "admin", private, all},
		{"manager private", "manager", private, all},
		{"admin other firm", "admin", foreign, none},
		{"user assigned", "user", mine, rights{true, true, false, true, true}},
		{"user created", "user", created, all},
		{"user project", "user", inProject, rights{true, true, false, true, true}},
		{"user private", "user", private, none},
		{"freelancer assigned", "viewer", mine, rights{see: true, finish: true}},
		{"freelancer project", "viewer", inProject, none},
		{"freelancer created", "viewer", created, none},
		{"unknown role project", "", inProject, none},
	} {
		actor := TaskActor{TenantID: tenant, UserID: me, Role: test.role}
		got := rights{test.task.VisibleTo(actor), test.task.EditableBy(actor), test.task.DeletableBy(actor),
			test.task.CanSetStatus(actor, TaskInProgress), test.task.CanSetStatus(actor, TaskDone)}
		if got != test.want {
			t.Errorf("%s: %+v, want %+v", test.name, got, test.want)
		}
	}
}
