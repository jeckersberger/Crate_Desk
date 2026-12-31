package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
)

func (s *rentalStoreStub) ExecutePackingLifecycle(ctx context.Context, tenant, actor uuid.UUID, c rental.PackingLifecycleCommand, verify postgres.RentalVerifier, packing postgres.PackingLifecycleVerifier) (*rental.PackingLifecycleResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	if s.verify {
		if err := verify(ctx, "project_exists", c.ProjectID); err != nil {
			return nil, err
		}
		if err := packing(ctx, c.PacklistID, c.ProjectID, c.Action, s.packingState); err != nil {
			return nil, err
		}
	}
	return &rental.PackingLifecycleResult{OperationID: c.OperationID}, nil
}

func TestPackingLifecycleHTTPTransitionWindows(t *testing.T) {
	tenant, actor, project, packlist := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		action, state, header, role string
		want                        int
	}{
		{rental.ClosePacking, "open", "packing", "manager", 200},
		{rental.ClosePacking, "open", "complete", "manager", 409},
		{rental.OpenPacking, "closed", "packing", "manager", 409},
		{rental.OpenPacking, "closed", "complete", "manager", 200},
		{rental.OpenPacking, "open", "packing", "manager", 200},
		{rental.OpenPacking, "open", "complete", "admin", 200},
		{rental.ClosePacking, "open", "packing", "user", 403},
		{rental.ClosePacking, "open", "packing", "", 401},
	} {
		t.Run(tc.action+tc.state+tc.header+tc.role, func(t *testing.T) {
			reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data := map[string]any{"id": project, "tenant_id": tenant, "status": "active"}
				if r.URL.Path == "/api/v1/packlists/"+packlist.String() {
					data["id"], data["project_id"], data["status"] = packlist, project, tc.header
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			defer reference.Close()
			store := &rentalStoreStub{verify: true, packingState: tc.state}
			req := testutil.NewJSONRequest("POST", "/api/v1/rental/packing-lifecycle-commands", rental.PackingLifecycleCommand{OperationID: uuid.New(), Action: tc.action, ProjectID: project, PacklistID: packlist})
			if tc.role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", tc.role))
			}
			w := httptest.NewRecorder()
			rentalRouter(store, reference.URL, "").ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 && (store.tenant != tenant || store.actor != actor) {
				t.Fatal("untrusted identity")
			}
		})
	}
}

func TestPackingLifecycleHTTPUnmappedLegacyItems(t *testing.T) {
	tenant, actor, project, packlist := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := map[string]any{"id": project, "tenant_id": tenant, "status": "active"}
		if r.URL.Path == "/api/v1/packlists/"+packlist.String() {
			data["id"], data["project_id"], data["status"] = packlist, project, "draft"
			data["reconciliation_required"] = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer reference.Close()
	token := "Bearer " + testutil.MakeTestToken(actor, tenant, "test@example.invalid", "manager")
	for _, action := range []string{rental.ClosePacking, rental.OpenPacking, ""} {
		var req *http.Request
		want := 200
		if action == "" {
			req = httptest.NewRequest("GET", "/api/v1/rental/packing?project_id="+project.String()+"&packlist_id="+packlist.String(), nil)
		} else {
			req = testutil.NewJSONRequest("POST", "/api/v1/rental/packing-lifecycle-commands", rental.PackingLifecycleCommand{OperationID: uuid.New(), Action: action, ProjectID: project, PacklistID: packlist})
			if action == rental.ClosePacking {
				want = 409
			}
		}
		req.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		rentalRouter(&rentalStoreStub{verify: true, packingState: "open"}, reference.URL, "").ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("action %q: status %d, want %d: %s", action, w.Code, want, w.Body.String())
		}
	}
}
