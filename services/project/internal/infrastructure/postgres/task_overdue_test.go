package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func TestOverdueTasksOneNoticePerPersonAndDay(t *testing.T) {
	f, ctx := newTaskFixture(t), context.Background()
	anna, bert, otherCompany := uuid.New(), uuid.New(), uuid.New()
	due := func(who *uuid.UUID, day string, change func(*domain.Task)) func(*domain.Task) {
		return func(task *domain.Task) {
			at, err := time.ParseInLocation(time.DateOnly, day, notify.Berlin)
			if err != nil {
				t.Fatal(err)
			}
			overdue := at.AddDate(0, 0, 1)
			task.AssigneeID, task.DueAt, task.OverdueAt = who, &at, &overdue
			if change != nil {
				change(task)
			}
		}
	}
	f.add("Kabel prüfen", due(&anna, "2026-04-29", nil), nil)
	f.add("Truss abholen", due(&anna, "2026-04-20", nil), nil)
	f.add("Heute fällig", due(&anna, "2026-04-30", nil), nil)
	f.add("Erledigt", due(&anna, "2026-04-20", func(task *domain.Task) {
		now := time.Now()
		task.Status, task.CompletedAt, task.CompletedBy = domain.TaskDone, &now, &anna
	}), nil)
	f.add("Niemandem zugewiesen", due(nil, "2026-04-20", nil), nil)
	f.add("Pult putzen", due(&bert, "2026-04-29", nil), nil)
	f.add("Andere Firma", due(&anna, "2026-04-29", func(task *domain.Task) { task.TenantID = otherCompany }), nil)

	run := func(day string) map[string]notify.Message {
		t.Helper()
		messages, err := application.OverdueTasks(f.TaskRepo)(ctx, day)
		if err != nil {
			t.Fatal(err)
		}
		byPerson := map[string]notify.Message{}
		for _, m := range messages {
			byPerson[m.TenantID.String()+m.UserID.String()] = m
		}
		if len(byPerson) != len(messages) {
			t.Fatalf("mehr als ein Hinweis je Person: %+v", messages)
		}
		return byPerson
	}
	first := run("2026-04-30")
	mine := first[f.project.TenantID.String()+anna.String()]
	if len(first) != 3 || mine.Title != "2 Aufgaben sind überfällig" || mine.Text != "Truss abholen, Kabel prüfen" || mine.Type != "task_due" {
		t.Fatalf("Hinweise: %+v", first)
	}
	if other := first[otherCompany.String()+anna.String()]; other.Title != "1 Aufgabe ist überfällig" || other.Text != "Andere Firma" {
		t.Fatalf("andere Firma: %+v", other)
	}
	again, tomorrow := run("2026-04-30"), run("2026-05-01")
	for key, m := range first {
		if again[key].ID != m.ID || tomorrow[key].ID == m.ID {
			t.Fatal("die Kennung gilt je Person und Tag")
		}
	}
}
