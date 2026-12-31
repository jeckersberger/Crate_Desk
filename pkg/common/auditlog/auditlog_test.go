package auditlog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDescribe(t *testing.T) {
	id := uuid.New()
	for name, tc := range map[string]struct {
		method, path, action, entity, step string
		withID, skipped                    bool
	}{
		"create":      {method: "POST", path: "/api/v1/projects/", action: ActionCreate, entity: "project"},
		"update":      {method: "PUT", path: "/api/v1/insurance-policies/" + id.String(), action: ActionUpdate, entity: "insurance-policy", withID: true},
		"step":        {method: "POST", path: "/api/v1/invoices/" + id.String() + "/payments", action: ActionExecute, entity: "invoice", step: "payments", withID: true},
		"dispatch":    {method: "DELETE", path: "/api/v1/flightcase-dispatches/" + id.String(), action: ActionDelete, entity: "flightcase-dispatch", withID: true},
		"setting":     {method: "PUT", path: "/api/v1/config/modules.enabled", action: ActionUpdate, entity: "config", step: "modules.enabled"},
		"read":        {method: "GET", path: "/api/v1/projects/", skipped: true},
		"calculation": {method: "POST", path: "/api/v1/equipment/availability-check", skipped: true},
		"prices":      {method: "POST", path: "/api/v1/pricing/calculate", skipped: true},
		"notice":      {method: "PATCH", path: "/api/v1/notifications/" + id.String() + "/read", skipped: true},
		"key shown":   {method: "POST", path: "/api/v1/auth/two-factor/setup", skipped: true},
		"second step": {method: "POST", path: "/api/v1/auth/two-factor/enable", action: ActionExecute, entity: "auth", step: "two-factor/enable"},
		"reset":       {method: "POST", path: "/api/v1/users/" + id.String() + "/two-factor/reset", action: ActionExecute, entity: "user", step: "two-factor/reset", withID: true},
		"disclosure":  {method: "POST", path: "/api/v1/customers/" + id.String() + "/disclosure", action: ActionExecute, entity: "customer", step: "disclosure", withID: true},
		"anonymize":   {method: "POST", path: "/api/v1/users/" + id.String() + "/anonymization", action: ActionExecute, entity: "user", step: "anonymization", withID: true},
		"what if":     {method: "POST", path: "/api/v1/contacts/" + id.String() + "/anonymization/preview", skipped: true},
		"price":       {method: "POST", path: "/api/v1/federation-loans/" + id.String() + "/quote", skipped: true},
		"what if too": {method: "POST", path: "/api/v1/projects/personal-data/preview", skipped: true},
		"internal":    {method: "POST", path: "/internal/v1/audit-events", skipped: true},
	} {
		t.Run(name, func(t *testing.T) {
			event, _, ok := describe(httptest.NewRequest(tc.method, tc.path, nil))
			if ok == tc.skipped {
				t.Fatalf("recorded=%v", ok)
			}
			if tc.skipped {
				return
			}
			if event.Action != tc.action || event.EntityType != tc.entity || event.Step != tc.step || (event.EntityID != nil) != tc.withID {
				t.Fatalf("unexpected event %+v", event)
			}
		})
	}
}

func auditServer(t *testing.T, statuses ...int) (*Recorder, chan Event, chan string) {
	t.Helper()
	events, tokens := make(chan Event, 10), make(chan string, 10)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls < len(statuses) {
			w.WriteHeader(statuses[calls])
			calls++
			return
		}
		var event Event
		if r.URL.Path != eventsPath || json.NewDecoder(r.Body).Decode(&event) != nil {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		events <- event
		tokens <- r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	recorder := NewRecorder(server.URL)
	recorder.backoff = time.Millisecond
	return recorder, events, tokens
}

func receive(t *testing.T, events chan Event) Event {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("no event delivered")
		return Event{}
	}
}

func respond(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

func TestServe_RecordsOnlySuccessfulChangesAndRetries(t *testing.T) {
	recorder, events, tokens := auditServer(t, http.StatusBadGateway, http.StatusServiceUnavailable)
	id := uuid.New()
	created := httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader(`{"secret":"x"}`))

	failed := httptest.NewRecorder()
	recorder.Serve(respond(http.StatusBadRequest, `{"error":{}}`), failed, created, "token")
	passed := httptest.NewRecorder()
	recorder.Serve(respond(http.StatusCreated, `{"data":{"id":"`+id.String()+`","name":"Sommerfest","status":"draft"}}`), passed, created, "token")

	event := receive(t, events)
	if event.EntityID == nil || *event.EntityID != id || event.Details["label"] != "Sommerfest" || event.Details["status"] != "draft" {
		t.Fatalf("unexpected event %+v", event)
	}
	if token := <-tokens; token != "Bearer token" {
		t.Fatalf("unexpected credentials %q", token)
	}
	if failed.Code != http.StatusBadRequest || passed.Code != http.StatusCreated || !strings.Contains(passed.Body.String(), "Sommerfest") {
		t.Fatal("the response must pass through unchanged")
	}
	if len(events) != 0 {
		t.Fatal("a rejected request must not be recorded")
	}
}

func TestServe_KeepsNamesOfPeopleOut(t *testing.T) {
	recorder, events, _ := auditServer(t)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/contacts", nil)
	recorder.Serve(respond(http.StatusCreated, `{"data":{"id":"`+uuid.NewString()+`","name":"Erika Muster"}}`), httptest.NewRecorder(), request, "token")
	if event := receive(t, events); event.EntityType != "contact" || len(event.Details) != 0 {
		t.Fatalf("unexpected event %+v", event)
	}
}

func TestRecordNow_ReportsAFailedDelivery(t *testing.T) {
	recorder, events, _ := auditServer(t)
	if err := recorder.RecordNow("token", Event{Action: ActionExecute, EntityType: "user", Step: "two-factor/reset"}); err != nil {
		t.Fatal(err)
	}
	if event := receive(t, events); event.ID == uuid.Nil || event.OccurredAt.IsZero() || event.Step != "two-factor/reset" {
		t.Fatalf("unexpected event %+v", event)
	}
	failing, _, _ := auditServer(t, http.StatusBadGateway)
	if failing.RecordNow("token", Event{}) == nil || (*Recorder)(nil).RecordNow("token", Event{}) == nil {
		t.Fatal("a missing entry must be reported")
	}
}

func TestNilRecorderOnlyServes(t *testing.T) {
	var recorder *Recorder
	response := httptest.NewRecorder()
	recorder.Serve(respond(http.StatusCreated, `{}`), response, httptest.NewRequest(http.MethodPost, "/api/v1/projects", nil), "token")
	recorder.Record("token", Event{})
	if response.Code != http.StatusCreated {
		t.Fatal("handler was not called")
	}
}
