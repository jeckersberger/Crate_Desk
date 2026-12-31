package application

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

const (
	reminderInterval = time.Minute
	reminderBatch    = 20
)

// TaskSender hands one message to the notification service.
type TaskSender interface {
	Send(ctx context.Context, n domain.TaskNotification, title, message string) error
}

// TaskReminder delivers assignment and deadline messages in the background, so
// saving a task never depends on the notification service.
type TaskReminder struct {
	outbox domain.TaskOutbox
	sender TaskSender
	signal chan struct{}
	logger zerolog.Logger
}

func NewTaskReminder(outbox domain.TaskOutbox, sender TaskSender, logger zerolog.Logger) *TaskReminder {
	return &TaskReminder{outbox: outbox, sender: sender, signal: make(chan struct{}, 1), logger: logger.With().Str("worker", "task_reminder").Logger()}
}

// Wake asks for a pass soon; it never blocks.
func (r *TaskReminder) Wake() {
	select {
	case r.signal <- struct{}{}:
	default:
	}
}

// Run works until the context ends.
func (r *TaskReminder) Run(ctx context.Context) {
	ticker := time.NewTicker(reminderInterval)
	defer ticker.Stop()
	for {
		r.Deliver(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-r.signal:
		}
	}
}

// Deliver queues reached deadlines and sends everything that is waiting. Failed
// messages stay queued and are repeated later.
func (r *TaskReminder) Deliver(ctx context.Context) {
	if err := r.outbox.QueueDue(ctx); err != nil {
		r.logger.Error().Err(err).Msg("queue due tasks")
	}
	for ctx.Err() == nil {
		batch, err := r.outbox.Claim(ctx, reminderBatch)
		if err != nil {
			r.logger.Error().Err(err).Msg("claim task notifications")
			return
		}
		for _, n := range batch {
			title, message := taskMessage(n)
			if err := r.sender.Send(ctx, n, title, message); err != nil {
				r.logger.Warn().Err(err).Str("task_id", n.Task.ID.String()).Msg("task notification failed, will be repeated")
				continue
			}
			if err := r.outbox.MarkSent(ctx, n.ID); err != nil {
				r.logger.Error().Err(err).Str("task_id", n.Task.ID.String()).Msg("mark task notification as sent")
			}
		}
		if len(batch) < reminderBatch {
			return
		}
	}
}

func taskMessage(n domain.TaskNotification) (title, message string) {
	title = "Neue Aufgabe: " + n.Task.Title
	if n.Kind == domain.TaskDue {
		title = "Aufgabe fällig: " + n.Task.Title
	}
	parts := []string{}
	if n.Task.DueAt != nil {
		due := "Fällig am " + n.Task.DueAt.In(domain.Berlin).Format("02.01.2006")
		if n.Task.HasTime() {
			due += n.Task.DueAt.In(domain.Berlin).Format(" um 15:04 Uhr")
		}
		parts = append(parts, due)
	}
	if n.Task.ProjectName != "" {
		parts = append(parts, "Projekt "+n.Task.ProjectName)
	}
	if n.Kind == domain.TaskAssigned && n.Task.CreatedByName != "" {
		parts = append(parts, "angelegt von "+n.Task.CreatedByName)
	}
	return shorten(title, 255), strings.Join(parts, ", ")
}

func shorten(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}
