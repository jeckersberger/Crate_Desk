package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

type reminderFake struct {
	waiting []domain.TaskNotification
	sent    []uuid.UUID
	fail    map[uuid.UUID]bool
	texts   []string
}

func (f *reminderFake) QueueDue(context.Context) error { return errors.New("database busy") }

func (f *reminderFake) Claim(context.Context, int) ([]domain.TaskNotification, error) {
	batch := f.waiting
	f.waiting = nil
	return batch, nil
}

func (f *reminderFake) MarkSent(_ context.Context, id uuid.UUID) error {
	f.sent = append(f.sent, id)
	return nil
}

func (f *reminderFake) Send(_ context.Context, n domain.TaskNotification, title, message string) error {
	f.texts = append(f.texts, title+"|"+message)
	if f.fail[n.ID] {
		return errors.New("notification service is down")
	}
	return nil
}

func TestReminderKeepsFailedMessages(t *testing.T) {
	task := domain.Task{Title: "Kabel prüfen", ProjectName: "Stadtfest", CreatedByName: "Anna Chef"}
	if err := task.SetDue("2026-07-15", "09:00"); err != nil {
		t.Fatal(err)
	}
	down, up := domain.TaskNotification{ID: uuid.New(), Kind: domain.TaskAssigned, Task: task}, domain.TaskNotification{ID: uuid.New(), Kind: domain.TaskDue, Task: task}
	fake := &reminderFake{waiting: []domain.TaskNotification{down, up}, fail: map[uuid.UUID]bool{down.ID: true}}
	NewTaskReminder(fake, fake, zerolog.Nop()).Deliver(context.Background())
	if len(fake.sent) != 1 || fake.sent[0] != up.ID {
		t.Fatalf("sent: %v", fake.sent)
	}
	want := []string{
		"Neue Aufgabe: Kabel prüfen|Fällig am 15.07.2026 um 09:00 Uhr, Projekt Stadtfest, angelegt von Anna Chef",
		"Aufgabe fällig: Kabel prüfen|Fällig am 15.07.2026 um 09:00 Uhr, Projekt Stadtfest",
	}
	if strings.Join(fake.texts, "\n") != strings.Join(want, "\n") {
		t.Fatalf("texts: %v", fake.texts)
	}
}
