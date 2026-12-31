package httphandler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

// taskStore keeps tasks in memory and remembers who would be notified.
type taskStore struct {
	tasks    map[uuid.UUID]domain.Task
	project  uuid.UUID
	notified []uuid.UUID
	filter   domain.TaskFilter
}

func (s *taskStore) visible(scope domain.TaskScope, task domain.Task) bool {
	role := "viewer"
	if scope.All {
		role = "admin"
	} else if scope.Team {
		role = "user"
	}
	return task.VisibleTo(domain.TaskActor{TenantID: scope.TenantID, UserID: scope.UserID, Role: role})
}

func (s *taskStore) List(_ context.Context, scope domain.TaskScope, filter domain.TaskFilter) ([]*domain.Task, int64, error) {
	s.filter = filter
	found := []*domain.Task{}
	for _, task := range s.tasks {
		if s.visible(scope, task) {
			found = append(found, &task)
		}
	}
	return found, int64(len(found)), nil
}

func (s *taskStore) Get(_ context.Context, scope domain.TaskScope, id uuid.UUID) (*domain.Task, error) {
	task, ok := s.tasks[id]
	if !ok || !s.visible(scope, task) {
		return nil, domain.ErrTaskNotFound
	}
	return &task, nil
}

func (s *taskStore) ProjectName(_ context.Context, _, project uuid.UUID) (string, error) {
	if project != s.project {
		return "", domain.ErrTaskProject
	}
	return "Stadtfest", nil
}

func (s *taskStore) save(task *domain.Task, notify *uuid.UUID) error {
	if notify != nil {
		s.notified = append(s.notified, *notify)
	}
	s.tasks[task.ID] = *task
	return nil
}

func (s *taskStore) Create(_ context.Context, task *domain.Task, notify *uuid.UUID) error {
	return s.save(task, notify)
}

func (s *taskStore) Update(_ context.Context, task *domain.Task, notify *uuid.UUID) error {
	if s.tasks[task.ID].Revision != task.Revision {
		return domain.ErrTaskChanged
	}
	task.Revision++
	return s.save(task, notify)
}

func (s *taskStore) Delete(_ context.Context, _, id uuid.UUID) error {
	delete(s.tasks, id)
	return nil
}

type taskPeople struct {
	names map[uuid.UUID]string
	down  bool
}

func (p *taskPeople) UserNames(context.Context, string) (map[uuid.UUID]string, error) {
	if p.down {
		return nil, domain.ErrTaskReference
	}
	return p.names, nil
}

func (p *taskPeople) CustomerName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "", domain.ErrTaskCustomer
}

func (p *taskPeople) EquipmentName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Mischpult", nil
}

type taskHarness struct {
	t                                *testing.T
	store                            *taskStore
	people                           *taskPeople
	router                           http.Handler
	tenant, admin, worker, freelance uuid.UUID
}

func newTaskHarness(t *testing.T) *taskHarness {
	h := &taskHarness{t: t, tenant: uuid.New(), admin: uuid.New(), worker: uuid.New(), freelance: uuid.New()}
	h.store = &taskStore{tasks: map[uuid.UUID]domain.Task{}, project: uuid.New()}
	h.people = &taskPeople{names: map[uuid.UUID]string{h.admin: "Anna Chef", h.worker: "Willi Werk", h.freelance: "Fritz Frei"}}
	r := chi.NewRouter()
	r.Use(testutil.TestJWTMiddleware())
	httphandler.NewTaskHandler(application.NewTaskService(h.store, h.people, func() {}, zerolog.Nop())).Routes(r)
	h.router = r
	return h
}

func (h *taskHarness) call(method, path string, body any, user uuid.UUID, role string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, testutil.WithAuth(testutil.NewJSONRequest(method, "/api/v1/tasks"+path, body), user, h.tenant, role+"@example.test", role))
	return w
}

func (h *taskHarness) create(body map[string]any) uuid.UUID {
	h.t.Helper()
	w := h.call(http.MethodPost, "", body, h.admin, "admin")
	testutil.AssertStatus(h.t, w, http.StatusCreated)
	return uuid.MustParse(testutil.ParseEnvelope(h.t, w)["id"].(string))
}

func TestTaskNeedsAnAccount(t *testing.T) {
	h := newTaskHarness(t)
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, testutil.NewJSONRequest(http.MethodGet, "/api/v1/tasks", nil))
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}

func TestTaskAssignmentNotifiesOnce(t *testing.T) {
	h := newTaskHarness(t)
	id := h.create(map[string]any{"title": " Kabel prüfen ", "assignee_id": h.worker, "due_date": "2026-07-15", "due_time": "09:00", "project_id": h.store.project})
	task := h.store.tasks[id]
	if task.Title != "Kabel prüfen" || task.AssigneeName != "Willi Werk" || task.CreatedByName != "Anna Chef" || task.ProjectName != "Stadtfest" {
		t.Fatalf("stored: %+v", task)
	}
	change := map[string]any{"title": "Kabel prüfen", "status": "in_progress", "priority": "high", "assignee_id": h.worker, "expected_revision": 1}
	testutil.AssertStatus(t, h.call(http.MethodPut, "/"+id.String(), change, h.admin, "admin"), http.StatusOK)
	if len(h.store.notified) != 1 || h.store.notified[0] != h.worker {
		t.Fatalf("notified: %v", h.store.notified)
	}
	// Taking a task over yourself needs no message.
	change["assignee_id"], change["expected_revision"] = h.admin, 2
	testutil.AssertStatus(t, h.call(http.MethodPut, "/"+id.String(), change, h.admin, "admin"), http.StatusOK)
	if len(h.store.notified) != 1 {
		t.Fatalf("notified: %v", h.store.notified)
	}
	stale := h.call(http.MethodPut, "/"+id.String(), change, h.admin, "admin")
	testutil.AssertStatus(t, stale, http.StatusConflict)
	testutil.AssertBodyContains(t, stale, "neu laden")
}

func TestTaskRejectsUnknownReferencesAndInput(t *testing.T) {
	h := newTaskHarness(t)
	for name, test := range map[string]struct {
		body map[string]any
		text string
	}{
		"title":    {map[string]any{"title": "  "}, "Titel"},
		"person":   {map[string]any{"title": "A", "assignee_id": uuid.New()}, "Person"},
		"project":  {map[string]any{"title": "A", "project_id": uuid.New()}, "Projekt"},
		"customer": {map[string]any{"title": "A", "customer_id": uuid.New()}, "Kunde"},
		"time":     {map[string]any{"title": "A", "due_time": "10:00"}, "Uhrzeit"},
		"status":   {map[string]any{"title": "A", "status": "later"}, "Erledigt"},
		"priority": {map[string]any{"title": "A", "priority": "urgent"}, "Priorität"},
	} {
		w := h.call(http.MethodPost, "", test.body, h.admin, "admin")
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		testutil.AssertBodyContains(t, w, test.text)
	}
	h.people.down = true
	testutil.AssertStatus(t, h.call(http.MethodPost, "", map[string]any{"title": "A", "assignee_id": h.worker}, h.admin, "admin"), http.StatusServiceUnavailable)
	if len(h.store.tasks) != 0 {
		t.Fatal("rejected tasks were stored")
	}
	// Without a person the task does not depend on the user service.
	h.create(map[string]any{"title": "A"})
	testutil.AssertStatus(t, h.call(http.MethodGet, "?view=all", nil, h.admin, "admin"), http.StatusBadRequest)
	testutil.AssertStatus(t, h.call(http.MethodGet, "?from=2027-02-30", nil, h.admin, "admin"), http.StatusBadRequest)
	testutil.AssertStatus(t, h.call(http.MethodGet, "?from=2027-02-01&to=2027-02-28", nil, h.admin, "admin"), http.StatusOK)
	if h.store.filter.From != "2027-02-01" || h.store.filter.To != "2027-02-28" {
		t.Fatalf("period: %+v", h.store.filter)
	}
}

func TestFreelancerOnlyFinishesOwnTasks(t *testing.T) {
	h := newTaskHarness(t)
	own := h.create(map[string]any{"title": "Rückgabe", "assignee_id": h.freelance, "project_id": h.store.project})
	other := h.create(map[string]any{"title": "Angebot", "assignee_id": h.worker, "project_id": h.store.project})
	list := h.call(http.MethodGet, "", nil, h.freelance, "viewer")
	testutil.AssertBodyContains(t, list, "Rückgabe")
	testutil.AssertBodyNotContains(t, list, "Angebot")
	testutil.AssertStatus(t, h.call(http.MethodGet, "/"+other.String(), nil, h.freelance, "viewer"), http.StatusNotFound)
	testutil.AssertStatus(t, h.call(http.MethodPost, "", map[string]any{"title": "Neu"}, h.freelance, "viewer"), http.StatusForbidden)
	testutil.AssertStatus(t, h.call(http.MethodPut, "/"+own.String(), map[string]any{"title": "Neu", "expected_revision": 1}, h.freelance, "viewer"), http.StatusForbidden)
	testutil.AssertStatus(t, h.call(http.MethodDelete, "/"+own.String(), nil, h.freelance, "viewer"), http.StatusForbidden)
	testutil.AssertStatus(t, h.call(http.MethodPatch, "/"+own.String()+"/status", map[string]any{"status": "in_progress", "expected_revision": 1}, h.freelance, "viewer"), http.StatusForbidden)
	testutil.AssertStatus(t, h.call(http.MethodPatch, "/"+other.String()+"/status", map[string]any{"status": "done", "expected_revision": 1}, h.freelance, "viewer"), http.StatusNotFound)
	h.people.down = true // finishing does not depend on other services
	w := h.call(http.MethodPatch, "/"+own.String()+"/status", map[string]any{"status": "done", "expected_revision": 1}, h.freelance, "viewer")
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, `"completed_by_name":"Fritz Frei"`)
	testutil.AssertBodyContains(t, w, `"can_edit":false`)
}

func TestUserEditsButDeletesOnlyOwnTasks(t *testing.T) {
	h := newTaskHarness(t)
	assigned := h.create(map[string]any{"title": "Lampe tauschen", "assignee_id": h.worker})
	private := h.create(map[string]any{"title": "Gehaltsgespräch", "assignee_id": h.admin})
	testutil.AssertStatus(t, h.call(http.MethodGet, "/"+private.String(), nil, h.worker, "user"), http.StatusNotFound)
	testutil.AssertStatus(t, h.call(http.MethodDelete, "/"+private.String(), nil, h.worker, "user"), http.StatusNotFound)
	testutil.AssertStatus(t, h.call(http.MethodDelete, "/"+assigned.String(), nil, h.worker, "user"), http.StatusForbidden)
	// Handing the task on removes it from the own view; the answer is still complete.
	w := h.call(http.MethodPut, "/"+assigned.String(), map[string]any{"title": "Lampe tauschen", "assignee_id": h.admin, "expected_revision": 1}, h.worker, "user")
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Anna Chef")
	testutil.AssertStatus(t, h.call(http.MethodGet, "/"+assigned.String(), nil, h.worker, "user"), http.StatusNotFound)
}
