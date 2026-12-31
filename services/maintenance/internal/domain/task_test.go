package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var testNow = time.Date(2026, 4, 10, 9, 30, 0, 0, time.UTC)

func newTask(status string) *MaintenanceTask {
	return &MaintenanceTask{EquipmentID: uuid.New(), Title: "Kabel prüfen", TaskType: TaskTypeRepair, Status: status, Priority: "high"}
}

func TestTaskTransitions(t *testing.T) {
	cases := []struct {
		from, to, action string
		want             error
	}{
		{TaskPending, TaskInProgress, "started", nil},
		{TaskPending, TaskCancelled, "cancelled", nil},
		{TaskInProgress, TaskPending, "paused", nil},
		{TaskInProgress, TaskCancelled, "cancelled", nil},
		{TaskCancelled, TaskPending, "reopened", nil},
		{TaskCancelled, TaskInProgress, "", ErrInvalidTransition},
		{TaskCompleted, TaskPending, "", ErrInvalidTransition},
		{TaskCompleted, TaskCancelled, "", ErrInvalidTransition},
		{TaskPending, TaskCompleted, "", ErrUseComplete},
		{TaskPending, "erledigt", "", ErrInvalidStatus},
	}
	for _, c := range cases {
		task := newTask(c.from)
		action, err := task.ChangeStatus(c.to, testNow)
		if !errors.Is(err, c.want) || action != c.action {
			t.Errorf("%s -> %s: action %q, err %v", c.from, c.to, action, err)
		}
		wantStatus := c.to
		if c.want != nil {
			wantStatus = c.from
		}
		if task.Status != wantStatus {
			t.Errorf("%s -> %s: status %s", c.from, c.to, task.Status)
		}
	}
}

func TestTaskKeepsFirstStart(t *testing.T) {
	task := newTask(TaskPending)
	for i, status := range []string{TaskInProgress, TaskPending, TaskInProgress} {
		if _, err := task.ChangeStatus(status, testNow.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if task.StartedAt == nil || !task.StartedAt.Equal(testNow) {
		t.Errorf("started_at = %v", task.StartedAt)
	}
}

func TestTaskComplete(t *testing.T) {
	task := newTask(TaskInProgress)
	task.Checklist = []ChecklistItem{{Text: "Stecker", Done: true}, {Text: "Gehäuse"}}
	if err := task.Complete(testNow); !errors.Is(err, ErrOpenChecklist) || task.Status != TaskInProgress {
		t.Fatalf("offener Prüfpunkt: %v, %s", err, task.Status)
	}
	task.CompletionNotes = "Gehäuse nicht vorhanden"
	if err := task.Complete(testNow); err != nil {
		t.Fatal(err)
	}
	if task.Status != TaskCompleted || task.CompletedAt == nil {
		t.Errorf("Status %s, completed_at %v", task.Status, task.CompletedAt)
	}
	if err := task.Complete(testNow); !errors.Is(err, ErrTaskAlreadyCompleted) {
		t.Errorf("zweiter Abschluss: %v", err)
	}
	if err := newTask(TaskCancelled).Complete(testNow); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("Abschluss nach Abbruch: %v", err)
	}
}

func TestTaskValidate(t *testing.T) {
	cases := map[string]struct {
		change func(*MaintenanceTask)
		want   error
	}{
		"gültig":           {func(*MaintenanceTask) {}, nil},
		"ohne Gerät":       {func(m *MaintenanceTask) { m.EquipmentID = uuid.Nil }, ErrEquipmentRequired},
		"leerer Titel":     {func(m *MaintenanceTask) { m.Title = "  " }, ErrTitleRequired},
		"langer Titel":     {func(m *MaintenanceTask) { m.Title = strings.Repeat("ä", 256) }, ErrTextTooLong},
		"Priorität":        {func(m *MaintenanceTask) { m.Priority = "sofort" }, ErrInvalidPriority},
		"alte Priorität":   {func(m *MaintenanceTask) { m.Priority = "normal" }, nil},
		"Aufgabenart":      {func(m *MaintenanceTask) { m.TaskType = "echeck" }, ErrInvalidTaskType},
		"Datum":            {func(m *MaintenanceTask) { m.DueDate = "2026-02-30" }, ErrInvalidDate},
		"negative Kosten":  {func(m *MaintenanceTask) { m.Cost = -1 }, ErrInvalidCost},
		"leerer Prüfpunkt": {func(m *MaintenanceTask) { m.Checklist = []ChecklistItem{{Text: " "}} }, ErrInvalidChecklist},
	}
	for name, c := range cases {
		task := newTask(TaskPending)
		c.change(task)
		if err := task.Validate(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, erwartet %v", name, err, c.want)
		}
	}
}

func TestScheduleDates(t *testing.T) {
	today := testNow
	plan := &MaintenanceSchedule{EquipmentID: uuid.New(), Name: "Jahresprüfung", IntervalDays: 30, IsActive: true}
	plan.ScheduleFirstDue(today)
	if plan.NextDueAt != "2026-05-10" {
		t.Errorf("erste Fälligkeit %s", plan.NextDueAt)
	}
	plan.RecordPerformed(testNow, today.AddDate(0, 0, 5))
	if plan.NextDueAt != "2026-05-15" || plan.LastPerformedAt == nil {
		t.Errorf("nach Wartung %s, %v", plan.NextDueAt, plan.LastPerformedAt)
	}

	plan.LastPerformedAt = nil
	if plan.SkipOccurrence("2026-01-01", today) || plan.NextDueAt != "2026-05-15" {
		t.Error("überholte Fälligkeit darf den Plan nicht ändern")
	}
	plan.NextDueAt = "2026-01-01"
	if !plan.SkipOccurrence("2026-01-01", today) || plan.NextDueAt != "2026-05-10" || plan.LastPerformedAt != nil {
		t.Errorf("ausgelassen: %s, %v", plan.NextDueAt, plan.LastPerformedAt)
	}
}

func TestScheduleValidate(t *testing.T) {
	valid := MaintenanceSchedule{EquipmentID: uuid.New(), Name: "Plan", IntervalDays: 30, NextDueAt: "2026-05-01", IsActive: true}
	cases := map[string]struct {
		change func(*MaintenanceSchedule)
		want   error
	}{
		"gültig":            {func(*MaintenanceSchedule) {}, nil},
		"Name":              {func(s *MaintenanceSchedule) { s.Name = "" }, ErrNameRequired},
		"Intervall":         {func(s *MaintenanceSchedule) { s.IntervalDays = 0 }, ErrInvalidInterval},
		"aktiv ohne Termin": {func(s *MaintenanceSchedule) { s.NextDueAt = "" }, ErrDueDateRequired},
		"pausiert":          {func(s *MaintenanceSchedule) { s.NextDueAt, s.IsActive = "", false }, nil},
		"Datum":             {func(s *MaintenanceSchedule) { s.NextDueAt = "01.05.2026" }, ErrInvalidDate},
	}
	for name, c := range cases {
		plan := valid
		c.change(&plan)
		if err := plan.Validate(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, erwartet %v", name, err, c.want)
		}
	}
}
