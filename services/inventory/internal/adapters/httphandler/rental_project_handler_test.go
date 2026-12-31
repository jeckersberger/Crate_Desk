package httphandler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func TestRentalProjectHTTPRolesAndStrictDTO(t *testing.T) {
	tenant, actor, project := uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		role  string
		extra bool
		want  int
	}{{"", false, 401}, {"user", false, 403}, {"viewer", false, 403}, {"manager", false, 200}, {"admin", false, 200}, {"admin", true, 400}} {
		t.Run(tc.role+strconv.Itoa(tc.want), func(t *testing.T) {
			store := &rentalStoreStub{}
			router := rentalRouter(store, "", "")
			body := map[string]any{"operation_id": uuid.New(), "project_id": project, "action": rental.CloseProject}
			if tc.extra {
				body["tenant_id"] = uuid.New()
			}
			req := testutil.NewJSONRequest("POST", "/api/v1/rental/project-commands", body)
			if tc.role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", tc.role))
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 && (store.actor != actor || store.tenant != tenant) {
				t.Fatal("untrusted lifecycle identity")
			}
			if tc.want != 200 && store.calls != 0 {
				t.Fatal("rejected command reached repository")
			}
		})
	}
}

func TestRentalProjectHTTPOpenRequiresStillTerminalMaster(t *testing.T) {
	tenant, actor, project := uuid.New(), uuid.New(), uuid.New()
	token := "Bearer " + testutil.MakeTestToken(actor, tenant, "test@example.invalid", "manager")
	for _, tc := range []struct {
		status, action string
		foreign        bool
		want           int
	}{{"active", rental.CloseProject, false, 200}, {"active", rental.OpenProject, false, 409}, {"completed", rental.OpenProject, false, 200}, {"cancelled", rental.OpenProject, false, 200}, {"archived", rental.OpenProject, false, 200}, {"invoiced", rental.OpenProject, false, 200}, {"completed", rental.CloseProject, false, 200}, {"completed", rental.OpenProject, true, 404}} {
		t.Run(tc.status+tc.action+strconv.Itoa(tc.want), func(t *testing.T) {
			reference := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != token {
					t.Error("missing authenticated project reference")
				}
				owner := tenant
				if tc.foreign {
					owner = uuid.New()
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": project, "tenant_id": owner, "status": tc.status}})
			}))
			defer reference.Close()
			router := rentalRouter(&rentalStoreStub{verify: true}, reference.URL, "")
			req := testutil.NewJSONRequest("POST", "/api/v1/rental/project-commands", rental.ProjectCommand{OperationID: uuid.New(), ProjectID: project, Action: tc.action})
			req.Header.Set("Authorization", token)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
		})
	}
}
