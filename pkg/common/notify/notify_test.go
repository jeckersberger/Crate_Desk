package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
)

func TestClientSendsCredentialAndReportsFailures(t *testing.T) {
	status, got := http.StatusCreated, map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/notifications" || r.Header.Get("X-Service-Credential") != "geheim" {
			t.Errorf("%s %v", r.URL.Path, r.Header)
		}
		got = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
	}))
	client, message := New(server.URL+"/", "geheim"), Message{ID: ID("a"), TenantID: uuid.New(), Type: "checks_due", Title: "Prüfungen"}
	for _, status = range []int{http.StatusCreated, http.StatusOK} {
		if err := client.Send(context.Background(), message); err != nil {
			t.Fatal(err)
		}
	}
	if _, named := got["user_id"]; named || got["title"] != "Prüfungen" {
		t.Fatalf("%v", got)
	}
	for _, status = range []int{http.StatusFound, http.StatusUnauthorized, http.StatusServiceUnavailable} {
		if client.Send(context.Background(), message) == nil {
			t.Fatalf("status %d darf nicht als zugestellt gelten", status)
		}
	}
	server.Close()
	if client.Send(context.Background(), message) == nil {
		t.Fatal("ohne Dienst darf nichts als zugestellt gelten")
	}
}

func TestFromEnvWithoutCredentialSendsNothing(t *testing.T) {
	t.Setenv("NOTIFICATION_SERVICE_CREDENTIAL", "")
	if FromEnv() != nil {
		t.Fatal("ohne Dienstschlüssel darf es keinen Absender geben")
	}
}

type memory struct {
	stored map[uuid.UUID]int
	down   bool
}

func (m *memory) Send(_ context.Context, message Message) error {
	if m.down {
		return errors.New("nicht erreichbar")
	}
	m.stored[message.ID]++
	return nil
}

func TestDailyRunsOncePerDayAndCatchesUp(t *testing.T) {
	at := func(text string) time.Time {
		value, err := time.ParseInLocation("2006-01-02 15:04", text, Berlin)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	service, runs := &memory{stored: map[uuid.UUID]int{}}, 0
	start := func() *Worker {
		return NewWorker(service, zerolog.Nop()).Every(func(_ context.Context, day string) ([]Message, error) {
			runs++
			return []Message{{ID: ID("checks", day)}}, nil
		})
	}
	worker := start()
	step := func(clock string, down bool, wantRuns, wantStored int) {
		t.Helper()
		worker.now, service.down = func() time.Time { return at(clock) }, down
		worker.Tick(context.Background())
		if runs != wantRuns || len(service.stored) != wantStored {
			t.Fatalf("%s: %d Läufe, %d Hinweise", clock, runs, len(service.stored))
		}
	}
	step("2026-05-01 06:59", false, 0, 0)
	step("2026-05-01 07:00", true, 1, 0)  // Dienst nicht erreichbar
	step("2026-05-01 07:01", false, 1, 0) // nicht jede Minute
	step("2026-05-01 07:10", false, 2, 1) // nachgeholt
	step("2026-05-01 07:30", false, 2, 1)
	worker = start() // Neustart am selben Tag
	step("2026-05-01 18:00", false, 3, 1)
	step("2026-05-02 09:30", false, 4, 2)
}

func TestPendingFailureDoesNotStopDaily(t *testing.T) {
	service := &memory{stored: map[uuid.UUID]int{}}
	worker := NewWorker(service, zerolog.Nop()).
		Always(func(context.Context) error { return errors.New("kaputt") }).
		Every(func(_ context.Context, day string) ([]Message, error) { return []Message{{ID: ID(day)}}, nil })
	worker.now = func() time.Time { return time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC) }
	worker.Tick(context.Background())
	if len(service.stored) != 1 {
		t.Fatal("die täglichen Hinweise fehlen")
	}
}
