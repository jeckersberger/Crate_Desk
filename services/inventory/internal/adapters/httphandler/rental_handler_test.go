package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
)

type rentalStoreStub struct {
	calls         int
	tenant, actor uuid.UUID
	verify        bool
	packingState  string
	planned       []rental.Allocation
}

func (s *rentalStoreStub) Execute(ctx context.Context, tenant, actor uuid.UUID, c rental.Command, verify postgres.RentalVerifier) (*rental.Result, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	if s.verify {
		if err := verify(ctx, "project", *c.ProjectID); err != nil {
			return nil, err
		}
		if c.LocationID != nil {
			if err := verify(ctx, "location", *c.LocationID); err != nil {
				return nil, err
			}
		}
	}
	return &rental.Result{OperationID: c.OperationID, Action: c.Action}, nil
}
func (s *rentalStoreStub) List(context.Context, uuid.UUID, uuid.UUID, bool) ([]rental.Allocation, error) {
	return append([]rental.Allocation{}, s.planned...), nil
}

func (s *rentalStoreStub) ExecuteRequirement(ctx context.Context, tenant, actor uuid.UUID, c rental.RequirementCommand, verify postgres.RentalVerifier) (*rental.RequirementResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.RequirementResult{OperationID: c.OperationID, Requirement: rental.Requirement{ID: c.RequirementID, ProjectID: c.ProjectID, EquipmentID: c.EquipmentID, Kind: c.Kind, Quantity: c.Quantity, StartsAt: c.StartsAt, EndsAt: c.EndsAt, Status: c.Status, Revision: c.ExpectedRevision + 1}}, nil
}
func (s *rentalStoreStub) ExecutePeriod(ctx context.Context, tenant, _ uuid.UUID, c rental.PeriodCommand, verify postgres.RentalVerifier) (*rental.PeriodResult, error) {
	s.calls++
	s.tenant = tenant
	return &rental.PeriodResult{OperationID: c.OperationID, ProjectID: c.ProjectID, Accepted: true, AcceptedAt: time.Now()}, nil
}
func (s *rentalStoreStub) LateReturns(context.Context, uuid.UUID, uuid.UUID) ([]rental.LateReturn, error) {
	return []rental.LateReturn{}, nil
}
func (s *rentalStoreStub) ListRequirements(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID) ([]rental.Requirement, error) {
	return []rental.Requirement{}, nil
}

func (s *rentalStoreStub) ExecuteProject(ctx context.Context, tenant, actor uuid.UUID, c rental.ProjectCommand, verify postgres.RentalVerifier) (*rental.ProjectResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	if s.verify {
		kind := "project_exists"
		if c.Action == rental.OpenProject {
			kind = "project_closed"
		}
		if err := verify(ctx, kind, c.ProjectID); err != nil {
			return nil, err
		}
	}
	state := "closed"
	if c.Action == rental.OpenProject {
		state = "open"
	}
	return &rental.ProjectResult{OperationID: c.OperationID, ProjectID: c.ProjectID, Action: c.Action, State: state}, nil
}
func rentalRouter(store *rentalStoreStub, projectURL, warehouseURL string) http.Handler {
	router := chi.NewRouter()
	router.Use(testutil.TestJWTMiddleware())
	h := httphandler.NewRentalHandler(store, projectURL, warehouseURL)
	router.Post("/api/v1/rental/packing-commands", h.PackingCommand)
	router.Post("/api/v1/rental/packing-lifecycle-commands", h.PackingLifecycleCommand)
	router.Get("/api/v1/rental/packing", h.Packing)
	router.Post("/api/v1/rental/commands", h.Command)
	router.Post("/api/v1/rental/project-commands", h.ProjectCommand)
	router.Post("/api/v1/rental/requirement-commands", h.RequirementCommand)
	router.Post("/api/v1/rental/period-commands", h.PeriodCommand)
	router.Get("/api/v1/rental/projects/{id}/late-returns", h.LateReturns)
	router.Get("/api/v1/rental/requirements", h.Requirements)
	return router
}
func TestRentalPeriodCommandRoles(t *testing.T) {
	tenant, project := uuid.New(), uuid.New()
	command := rental.PeriodCommand{OperationID: uuid.New(), ProjectID: project, Moves: []rental.PeriodMove{{StartsAt: time.Now(), EndsAt: time.Now().Add(time.Hour)}}}
	for role, want := range map[string]int{"": 401, "viewer": 403, "user": 403, "manager": 200, "admin": 200} {
		store := &rentalStoreStub{}
		router := rentalRouter(store, "", "")
		send := func(method, path string, body any) int {
			req := testutil.NewJSONRequest(method, path, body)
			if role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "test@example.invalid", role))
			}
			answer := httptest.NewRecorder()
			router.ServeHTTP(answer, req)
			return answer.Code
		}
		if got := send(http.MethodPost, "/api/v1/rental/period-commands", command); got != want || (want == 200) != (store.tenant == tenant) {
			t.Errorf("%q: %d", role, got)
		}
		// Reading the warning is allowed for everyone who is signed in.
		read := 200
		if role == "" {
			read = 401
		}
		if got := send(http.MethodGet, "/api/v1/rental/projects/"+project.String()+"/late-returns", nil); got != read {
			t.Errorf("late returns %q: %d", role, got)
		}
		if role == "admin" && send(http.MethodPost, "/api/v1/rental/period-commands", map[string]any{"tenant_id": uuid.New()}) != 400 {
			t.Error("unknown field accepted")
		}
	}
}

func TestRentalHTTPRoleAndTrustedTenant(t *testing.T) {
	tenant, actor, project := uuid.New(), uuid.New(), uuid.New()
	tests := []struct {
		role, action string
		want         int
	}{{"", rental.Checkout, 401}, {"viewer", rental.Checkout, 403}, {"viewer", rental.Allocate, 403}, {"user", rental.Allocate, 200}, {"user", rental.Release, 403}, {"user", rental.Checkout, 200}, {"user", rental.Checkin, 200}, {"manager", rental.Allocate, 200}, {"admin", rental.Release, 200}}
	for _, tt := range tests {
		t.Run(tt.role+tt.action, func(t *testing.T) {
			store := &rentalStoreStub{}
			router := rentalRouter(store, "", "")
			req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/rental/commands", rental.Command{OperationID: uuid.New(), Action: tt.action, ProjectID: &project, EquipmentID: uuid.New(), Quantity: 1})
			if tt.role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", tt.role))
			}
			req.Header.Set("X-Tenant-ID", uuid.NewString())
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tt.want == 200 && (store.tenant != tenant || store.actor != actor) {
				t.Fatal("did not use authenticated identity")
			}
			if tt.want != 200 && store.calls != 0 {
				t.Fatal("unauthorized command reached store")
			}
		})
	}
}

func TestWarehouseStaffOnlyAddsToThePlan(t *testing.T) {
	project, equipment, requirement := uuid.New(), uuid.New(), uuid.New()
	start, end := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	later := end.Add(time.Hour)
	planned := []rental.Allocation{
		{EquipmentID: equipment, Quantity: 3, StartsAt: &start, EndsAt: &end, Status: "planned"},
		{EquipmentID: equipment, Quantity: 9, StartsAt: &start, EndsAt: &later, Status: "planned", RequirementID: &requirement},
		{EquipmentID: equipment, Quantity: 8, Status: "released"},
	}
	for name, tt := range map[string]struct {
		role     string
		quantity int
		end      *time.Time
		want     int
	}{
		"one more":            {"user", 4, &end, 200},
		"same again":          {"user", 3, &end, 200},
		"less":                {"user", 2, &end, 403},
		"other times":         {"user", 4, &later, 403},
		"without an end":      {"user", 4, nil, 403},
		"the office may":      {"manager", 1, &later, 200},
		"others may not look": {"viewer", 4, &end, 403},
	} {
		t.Run(name, func(t *testing.T) {
			store := &rentalStoreStub{planned: planned}
			req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/rental/commands", rental.Command{OperationID: uuid.New(), Action: rental.Allocate, ProjectID: &project, EquipmentID: equipment, Quantity: tt.quantity, StartsAt: &start, EndsAt: tt.end})
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "test@example.invalid", tt.role))
			w := httptest.NewRecorder()
			rentalRouter(store, "", "").ServeHTTP(w, req)
			if w.Code != tt.want || (store.calls == 1) != (tt.want == 200) {
				t.Fatalf("status %d, calls %d: %s", w.Code, store.calls, w.Body.String())
			}
		})
	}
}

func TestRentalHTTPVerifiesReferencesWithForwardedJWT(t *testing.T) {
	tenant, actor, project, location := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	token := "Bearer " + testutil.MakeTestToken(actor, tenant, "test@example.invalid", "manager")
	reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != token {
			t.Error("missing forwarded JWT")
		}
		id := project
		if r.URL.Path == "/api/v1/locations/"+location.String() {
			id = location
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id, "tenant_id": tenant, "is_active": true}})
	}))
	defer reference.Close()
	store := &rentalStoreStub{verify: true}
	router := rentalRouter(store, reference.URL, reference.URL)
	req := testutil.NewJSONRequest("POST", "/api/v1/rental/commands", rental.Command{OperationID: uuid.New(), Action: rental.Checkout, EquipmentID: uuid.New(), ProjectID: &project, LocationID: &location, Quantity: 1})
	req.Header.Set("Authorization", token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}
func TestRentalHTTPRejectsForeignProject(t *testing.T) {
	tenant, actor, project := uuid.New(), uuid.New(), uuid.New()
	reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": project, "tenant_id": uuid.New()}})
	}))
	defer reference.Close()
	store := &rentalStoreStub{verify: true}
	router := rentalRouter(store, reference.URL, "")
	req := testutil.NewJSONRequest("POST", "/api/v1/rental/commands", rental.Command{OperationID: uuid.New(), Action: rental.Allocate, EquipmentID: uuid.New(), ProjectID: &project, Quantity: 1})
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", "manager"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != apperrors.ErrNotFound.HTTPStatus {
		t.Fatalf("foreign reference status %d", w.Code)
	}
}

func TestRentalHTTPRejectsTerminalProjects(t *testing.T) {
	for _, status := range []string{"completed", "cancelled", "archived", "invoiced"} {
		t.Run(status, func(t *testing.T) {
			tenant, actor, project := uuid.New(), uuid.New(), uuid.New()
			reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": project, "tenant_id": tenant, "status": status}})
			}))
			defer reference.Close()
			router := rentalRouter(&rentalStoreStub{verify: true}, reference.URL, "")
			req := testutil.NewJSONRequest("POST", "/api/v1/rental/commands", rental.Command{OperationID: uuid.New(), Action: rental.Allocate, EquipmentID: uuid.New(), ProjectID: &project, Quantity: 1})
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", "manager"))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 409 {
				t.Fatalf("terminal project status %d: %s", w.Code, w.Body.String())
			}
		})
	}
}
