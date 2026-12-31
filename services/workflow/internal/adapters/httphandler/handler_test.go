package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/application"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

type body = map[string]any

type harness struct {
	router   http.Handler
	defRepo  *mockDefRepo
	instRepo *mockInstRepo
}

func newHarness() *harness {
	h := &harness{defRepo: &mockDefRepo{}, instRepo: &mockInstRepo{}}
	logger := zerolog.Nop()
	defs := application.NewDefinitionService(h.defRepo, mockServices{}, logger)
	instances := application.NewInstanceService(h.instRepo, h.defRepo, mockServices{}, mockServices{}, logger)
	noop := func(next http.Handler) http.Handler { return next }
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	h.router = httphandler.NewRouter(
		httphandler.NewDefinitionHandler(defs, logger), httphandler.NewInstanceHandler(instances, logger),
		httphandler.NewTemplateHandler(defs, logger), ok, ok, testutil.TestJWTMiddleware(), noop, noop, noop)
	return h
}

func (h *harness) call(role, method, path string, payload any) *httptest.ResponseRecorder {
	req := testutil.NewJSONRequest(method, path, payload)
	if role != "" {
		req = testutil.WithAuth(req, uuid.New(), uuid.New(), "leitung@example.invalid", role)
	}
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func TestReadEndpoints(t *testing.T) {
	h := newHarness()
	id := uuid.NewString()
	for _, path := range []string{"/workflow-definitions", "/workflow-definitions/" + id, "/workflow-instances", "/workflow-instances/" + id, "/workflow-templates"} {
		testutil.AssertStatus(t, h.call("viewer", http.MethodGet, "/api/v1"+path, nil), http.StatusOK)
		testutil.AssertStatus(t, h.call("", http.MethodGet, "/api/v1"+path, nil), http.StatusUnauthorized)
	}
	testutil.AssertBodyContains(t, h.call("viewer", http.MethodGet, "/api/v1/workflow-definitions", nil), "Rücknahme")
	h.defRepo.getByIDFn = func(uuid.UUID, uuid.UUID) (*domain.WorkflowDefinition, error) {
		return nil, domain.ErrDefinitionNotFound
	}
	h.instRepo.getByIDFn = func(uuid.UUID, uuid.UUID) (*domain.WorkflowInstance, error) { return nil, domain.ErrInstanceNotFound }
	testutil.AssertStatus(t, h.call("viewer", http.MethodGet, "/api/v1/workflow-definitions/"+id, nil), http.StatusNotFound)
	testutil.AssertStatus(t, h.call("viewer", http.MethodGet, "/api/v1/workflow-instances/"+id, nil), http.StatusNotFound)
}

func TestWritesRequireManager(t *testing.T) {
	h := newHarness()
	id := uuid.NewString()
	steps := []body{{"name": "Zählen", "description": "", "notify_user_id": nil}}
	for _, tt := range []struct {
		method, path string
		payload      body
		want         int
	}{
		{http.MethodPost, "/workflow-definitions", body{"name": "A", "description": "", "steps": steps}, http.StatusCreated},
		{http.MethodPost, "/workflow-definitions/from-template", body{"template_name": "Elektroprüfung"}, http.StatusCreated},
		{http.MethodPut, "/workflow-definitions/" + id, body{"is_active": false}, http.StatusOK},
		{http.MethodPost, "/workflow-instances", body{"definition_id": id, "reference_type": "project", "reference_id": id, "reference_label": "", "notes": ""}, http.StatusCreated},
		{http.MethodPost, "/workflow-instances/" + id + "/action", body{"action": "complete", "comment": "", "expected_revision": 1}, http.StatusOK},
		{http.MethodPost, "/workflow-instances/" + id + "/notify", nil, http.StatusConflict}, // step has no recipient
	} {
		testutil.AssertStatus(t, h.call("user", tt.method, "/api/v1"+tt.path, tt.payload), http.StatusForbidden)
		testutil.AssertStatus(t, h.call("manager", tt.method, "/api/v1"+tt.path, tt.payload), tt.want)
	}
	if h.instRepo.updated == nil || h.instRepo.updated.Status != domain.StatusCompleted {
		t.Fatalf("last step did not complete the workflow: %+v", h.instRepo.updated)
	}
}

func TestInvalidBodies(t *testing.T) {
	h := newHarness()
	id := uuid.NewString()
	for _, tt := range []struct {
		path    string
		payload body
		want    int
	}{
		{"/workflow-definitions", body{"name": "A", "steps": []body{}}, http.StatusBadRequest},
		{"/workflow-definitions", body{"name": "A", "steps": []body{{"name": "B", "send_email": true}}}, http.StatusBadRequest},
		{"/workflow-definitions/from-template", body{"template_name": "?"}, http.StatusNotFound},
		{"/workflow-instances", body{"definition_id": id, "reference_type": "invoice", "reference_id": id}, http.StatusBadRequest},
		{"/workflow-instances/" + id + "/action", body{"action": "escalate", "expected_revision": 1}, http.StatusBadRequest},
		{"/workflow-instances/" + id + "/action", body{"action": "complete"}, http.StatusConflict},
		{"/workflow-instances/keine-id/action", body{"action": "complete"}, http.StatusBadRequest},
	} {
		testutil.AssertStatus(t, h.call("admin", http.MethodPost, "/api/v1"+tt.path, tt.payload), tt.want)
	}
	if h.defRepo.created != nil || h.instRepo.updated != nil {
		t.Fatal("invalid data was stored")
	}
}

func TestInstanceFilters(t *testing.T) {
	h := newHarness()
	definition, project := uuid.New(), uuid.New()
	path := "/api/v1/workflow-instances?status=active&definition_id=" + definition.String() + "&reference_id=" + project.String()
	testutil.AssertStatus(t, h.call("viewer", http.MethodGet, path, nil), http.StatusOK)
	if f := h.instRepo.filter; *f.Status != "active" || *f.DefinitionID != definition || *f.ReferenceID != project {
		t.Fatalf("filter %+v", f)
	}
	for _, query := range []string{"status=pending", "definition_id=x"} {
		testutil.AssertStatus(t, h.call("viewer", http.MethodGet, "/api/v1/workflow-instances?"+query, nil), http.StatusBadRequest)
	}
}

// The assignee is taken from the token; the request body cannot name one.
func TestAssignedUserCompletesOwnStepOverHTTP(t *testing.T) {
	assignee, tenant := uuid.New(), uuid.New()
	path := "/api/v1/workflow-instances/" + uuid.NewString()
	complete := body{"action": "complete", "comment": "", "expected_revision": 1}
	for _, tt := range []struct {
		name, role, path string
		user             uuid.UUID
		payload          body
		want             int
	}{
		{"assignee", "user", "/action", assignee, complete, http.StatusOK},
		{"other user", "user", "/action", uuid.New(), complete, http.StatusForbidden},
		{"assigned viewer", "viewer", "/action", assignee, complete, http.StatusForbidden},
		{"assignee in body", "user", "/action", uuid.New(), body{"action": "complete", "expected_revision": 1, "performed_by": assignee}, http.StatusBadRequest},
		{"cancel", "user", "/action", assignee, body{"action": "cancel", "expected_revision": 1}, http.StatusForbidden},
		{"reopen", "user", "/action", assignee, body{"action": "reopen", "expected_revision": 1}, http.StatusForbidden},
		{"notify", "user", "/notify", assignee, nil, http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			h.instRepo.getByIDFn = func(id, tid uuid.UUID) (*domain.WorkflowInstance, error) {
				return &domain.WorkflowInstance{ID: id, TenantID: tid, Status: domain.StatusActive, Revision: 1, Steps: []domain.WorkflowStep{{Name: "Zählen", NotifyUserID: &assignee}, {Name: "Prüfen"}}}, nil
			}
			req := testutil.WithAuth(testutil.NewJSONRequest(http.MethodPost, path+tt.path, tt.payload), tt.user, tenant, "lager@example.invalid", tt.role)
			w := httptest.NewRecorder()
			h.router.ServeHTTP(w, req)
			testutil.AssertStatus(t, w, tt.want)
			if stored := h.instRepo.updated != nil; stored != (tt.want == http.StatusOK) {
				t.Fatalf("stored = %t", stored)
			}
		})
	}
}
