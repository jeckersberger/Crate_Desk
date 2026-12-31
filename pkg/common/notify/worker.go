package notify

import (
	"context"
	"errors"
	"time"
	_ "time/tzdata" // Europe/Berlin ohne Systemdaten

	"github.com/rs/zerolog"
)

const (
	interval = time.Minute
	// repeatDaily ist der Abstand, in dem tägliche Hinweise nach einer Störung wiederholt werden.
	repeatDaily = 10 * time.Minute
	// dailyFrom ist die Stunde, ab der die Hinweise des Tages verschickt werden.
	dailyFrom = 7
)

// Daily stellt die Hinweise eines Tages zusammen. day ist der Tag in Deutschland
// (2026-05-01). Die Kennungen müssen den Tag enthalten und dürfen sich bei einem
// zweiten Aufruf nicht ändern: Nach einem Neustart läuft der Tag noch einmal. Neben
// einem Fehler dürfen Hinweise stehen, die schon verschickt werden können.
type Daily func(ctx context.Context, day string) ([]Message, error)

type dailyTask struct {
	run  Daily
	done string // letzter vollständig erledigter Tag
	next time.Time
}

// Worker verschickt Hinweise im Hintergrund, damit kein Vorgang vom
// Benachrichtigungsdienst abhängt.
type Worker struct {
	sender Sender
	daily  []*dailyTask
	// pending verschickt, was seit dem letzten Lauf angefallen ist.
	pending []func(context.Context) error
	signal  chan struct{}
	now     func() time.Time
	logger  zerolog.Logger
}

func NewWorker(sender Sender, logger zerolog.Logger) *Worker {
	return &Worker{sender: sender, signal: make(chan struct{}, 1), now: time.Now, logger: logger.With().Str("worker", "notify").Logger()}
}

// Every nimmt eine Aufgabe auf, die einmal am Tag läuft, bis alles zugestellt ist.
func (w *Worker) Every(daily Daily) *Worker {
	w.daily = append(w.daily, &dailyTask{run: daily})
	return w
}

// Always nimmt eine Aufgabe auf, die jede Minute und nach Wake läuft.
func (w *Worker) Always(pending func(context.Context) error) *Worker {
	w.pending = append(w.pending, pending)
	return w
}

// Wake bittet um einen baldigen Lauf und wartet nie.
func (w *Worker) Wake() {
	select {
	case w.signal <- struct{}{}:
	default:
	}
}

// Run arbeitet, bis ctx endet.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		w.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.signal:
		}
	}
}

// Tick erledigt alles, was gerade ansteht.
func (w *Worker) Tick(ctx context.Context) {
	for _, pending := range w.pending {
		if err := pending(ctx); err != nil && ctx.Err() == nil {
			w.logger.Warn().Err(err).Msg("notifications not delivered, will be repeated")
		}
	}
	now := w.now().In(Berlin)
	day := now.Format(time.DateOnly)
	for _, task := range w.daily {
		if now.Hour() < dailyFrom || task.done == day || now.Before(task.next) {
			continue
		}
		task.next = now.Add(repeatDaily)
		if err := w.sendDaily(ctx, task.run, day); err != nil {
			if ctx.Err() == nil {
				w.logger.Warn().Err(err).Str("day", day).Msg("daily notifications not complete, will be repeated")
			}
			continue
		}
		task.done = day
	}
}

func (w *Worker) sendDaily(ctx context.Context, daily Daily, day string) error {
	// Ein Fehler bei einer Firma darf die anderen nicht aufhalten.
	messages, failed := daily(ctx, day)
	for _, m := range messages {
		failed = errors.Join(failed, w.sender.Send(ctx, m))
	}
	return failed
}

// Berlin ist die Zeitzone aller Fristen.
var Berlin = func() *time.Location {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return zone
}()
