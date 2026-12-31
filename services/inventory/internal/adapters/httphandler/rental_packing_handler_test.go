package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
)

func (s *rentalStoreStub) ExecutePacking(ctx context.Context, tenant, actor uuid.UUID, c rental.PackingCommand, verify postgres.RentalVerifier, packing postgres.PackingVerifier) (*rental.PackingResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	if s.verify {
		if err := verify(ctx, "project", c.ProjectID); err != nil {
			return nil, err
		}
		if err := packing(ctx, c.PacklistID, c.ProjectID); err != nil {
			return nil, err
		}
	}
	return &rental.PackingResult{OperationID: c.OperationID}, nil
}

func TestPackingHTTPStrictDTO(t *testing.T) {
	for _, body := range []string{`{"tenant_id":"ignored"}`, `{} {}`} {
		store := &rentalStoreStub{}
		req := httptest.NewRequest("POST", "/api/v1/rental/packing-commands", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "test@example.invalid", "admin"))
		w := httptest.NewRecorder()
		rentalRouter(store, "", "").ServeHTTP(w, req)
		if w.Code != 400 || store.calls != 0 {
			t.Fatalf("invalid DTO reached store: %d", w.Code)
		}
	}
}

func TestPackingHTTPCompletedHeaderBlocksNewCommandsButAllowsReads(t *testing.T) {
	tenant, actor, project, packlist := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := map[string]any{"id": project, "tenant_id": tenant, "status": "active"}
		if r.URL.Path == "/api/v1/packlists/"+packlist.String() {
			data["id"], data["project_id"], data["status"] = packlist, project, "complete"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer reference.Close()
	token := "Bearer " + testutil.MakeTestToken(actor, tenant, "test@example.invalid", "manager")
	for _, action := range []string{rental.BindPacking, rental.SetPacked, rental.UnbindPacking} {
		req := testutil.NewJSONRequest("POST", "/api/v1/rental/packing-commands", rental.PackingCommand{OperationID: uuid.New(), Action: action, ItemID: uuid.New(), PacklistID: packlist, ProjectID: project, AllocationID: uuid.New()})
		req.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		rentalRouter(&rentalStoreStub{verify: true}, reference.URL, "").ServeHTTP(w, req)
		if w.Code != 409 {
			t.Fatalf("completed header accepted %s: %d", action, w.Code)
		}
	}
	req := httptest.NewRequest("GET", "/api/v1/rental/packing?project_id="+project.String()+"&packlist_id="+packlist.String(), nil)
	req.Header.Set("Authorization", token)
	w := httptest.NewRecorder()
	rentalRouter(&rentalStoreStub{}, reference.URL, "").ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("completed header prevented read: %d", w.Code)
	}
}
func (s *rentalStoreStub) ListPacking(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID) ([]rental.PackingLine, error) {
	return []rental.PackingLine{}, nil
}

func TestPackingHTTPAuthAndParents(t *testing.T) {
	tenant, actor, project, packlist := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		role                     string
		wrongParent, wrongTenant bool
		want                     int
	}{{"", false, false, 401}, {"user", false, false, 403}, {"manager", false, false, 200}, {"admin", true, false, 404}, {"admin", false, true, 404}} {
		t.Run(tc.role+http.StatusText(tc.want), func(t *testing.T) {
			token := "Bearer " + testutil.MakeTestToken(actor, tenant, "test@example.invalid", tc.role)
			reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != token {
					t.Error("missing forwarded identity")
				}
				data := map[string]any{"id": project, "tenant_id": tenant, "status": "active"}
				if r.URL.Path == "/api/v1/packlists/"+packlist.String() {
					data["id"] = packlist
					data["project_id"] = project
					if tc.wrongParent {
						data["project_id"] = uuid.New()
					}
					if tc.wrongTenant {
						data["tenant_id"] = uuid.New()
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			defer reference.Close()
			store := &rentalStoreStub{verify: true}
			router := rentalRouter(store, reference.URL, "")
			req := testutil.NewJSONRequest("POST", "/api/v1/rental/packing-commands", rental.PackingCommand{OperationID: uuid.New(), Action: rental.BindPacking, ItemID: uuid.New(), PacklistID: packlist, ProjectID: project, AllocationID: uuid.New()})
			if tc.role != "" {
				req.Header.Set("Authorization", token)
			}
			req.Header.Set("X-Tenant-ID", uuid.NewString())
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 && (store.tenant != tenant || store.actor != actor) {
				t.Fatal("untrusted identity")
			}
		})
	}
}
