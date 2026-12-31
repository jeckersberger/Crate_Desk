package httphandler

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type flightcaseStoreStub struct {
	RentalStore
	FlightcaseStore
	calls         int
	tenant, actor uuid.UUID
	check         rental.FlightcaseCheck
}

func (s *flightcaseStoreStub) CreateFlightcase(_ context.Context, tenant, actor uuid.UUID, c rental.FlightcaseCreate) (*rental.FlightcaseManagementResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.FlightcaseManagementResult{OperationID: c.OperationID}, nil
}
func (s *flightcaseStoreStub) CheckFlightcase(_ context.Context, tenant, actor, id uuid.UUID, c rental.FlightcaseCheck) (*rental.FlightcaseReport, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	s.check = c
	return &rental.FlightcaseReport{OperationID: c.OperationID, CaseID: id}, nil
}
func (s *flightcaseStoreStub) ListFlightcases(_ context.Context, tenant uuid.UUID, page, perPage int, search, active string) ([]rental.FlightcaseHeader, int64, error) {
	s.calls++
	s.tenant = tenant
	return []rental.FlightcaseHeader{}, 0, nil
}
func (s *flightcaseStoreStub) ResolveFlightcaseOperation(_ context.Context, tenant, actor, op uuid.UUID, c rental.FlightcaseResolve) (*rental.FlightcaseResolution, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.FlightcaseResolution{OperationID: op, CaseID: c.CaseID, Command: c.Command, Outcome: "cancelled"}, nil
}
func flightcaseRouter(s *flightcaseStoreStub) http.Handler {
	identity := func(next http.Handler) http.Handler { return next }
	health := func(http.ResponseWriter, *http.Request) {}
	return NewRouter(nil, nil, nil, nil, nil, nil, nil, nil, health, health, testutil.TestJWTMiddleware(), identity, identity, identity, NewRentalHandler(s, "", ""))
}
func TestFlightcaseHTTPRoutesRolesAndStrictQuantities(t *testing.T) {
	tenant, actor, id, equipment := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	good := `{"operation_id":"` + uuid.NewString() + `","expected_revision":1,"snapshot_sha256":"` + strings.Repeat("a", 64) + `","measurements":[{"equipment_id":"` + equipment.String() + `","quantity":null}],"observations":[],"notes":""}`
	cases := []struct {
		name, role, body string
		status           int
	}{
		{"user", "user", good, 200}, {"manager", "manager", good, 200}, {"viewer", "viewer", good, 403}, {"unauth", "", good, 401},
		{"zero", "user", strings.Replace(good, `"quantity":null`, `"quantity":0`, 1), 200},
		{"blank", "user", strings.Replace(good, `"quantity":null`, `"quantity":""`, 1), 400},
		{"absent", "user", strings.Replace(good, `,"quantity":null`, "", 1), 400},
		{"negative", "user", strings.Replace(good, `"quantity":null`, `"quantity":-1`, 1), 400},
		{"fraction", "user", strings.Replace(good, `"quantity":null`, `"quantity":1.5`, 1), 400},
		{"too-large", "user", strings.Replace(good, `"quantity":null`, `"quantity":1000001`, 1), 400},
		{"duplicate-nested", "user", strings.Replace(good, `"quantity":null`, `"quantity":0,"quantity":1`, 1), 400},
		{"unknown-nested", "user", strings.Replace(good, `"quantity":null`, `"quantity":null,"surprise":true`, 1), 400},
		{"null-observations", "user", strings.Replace(good, `"observations":[]`, `"observations":null`, 1), 400},
		{"trailing", "user", good + `{}`, 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &flightcaseStoreStub{}
			req := httptest.NewRequest("POST", "/api/v1/flightcases/"+id.String()+"/checks", strings.NewReader(tc.body))
			if tc.role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "case@test.invalid", tc.role))
			}
			req.Header.Set("X-Tenant-ID", uuid.NewString())
			w := httptest.NewRecorder()
			flightcaseRouter(store).ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status%d wanted%d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.status == 200 {
				if store.calls != 1 || store.actor != actor || store.tenant != tenant || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("scope/cache incorrect")
				}
			} else if store.calls != 0 {
				t.Fatal("invalid reachedstore")
			}
		})
	}
}
func TestFlightcaseHTTPCreateResolverAndPagination(t *testing.T) {
	tenant, actor := uuid.New(), uuid.New()
	op := uuid.New()
	create := rental.FlightcaseCreate{OperationID: op, Name: "Synthetic", Barcode: "", Description: "", Items: []rental.FlightcaseExpected{}}
	for _, role := range []string{"admin", "manager", "user", "viewer"} {
		store := &flightcaseStoreStub{}
		req := testutil.NewJSONRequest("POST", "/api/v1/flightcases/create-commands", create)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "case@test.invalid", role))
		w := httptest.NewRecorder()
		flightcaseRouter(store).ServeHTTP(w, req)
		want := 403
		if role == "admin" || role == "manager" {
			want = 200
		}
		if w.Code != want {
			t.Fatal(role, w.Code, w.Body.String())
		}
	}
	raw, _ := json.Marshal(create)
	resolve := rental.FlightcaseResolve{CaseID: nil, Action: "create", Command: raw}
	store := &flightcaseStoreStub{}
	req := testutil.NewJSONRequest("POST", "/api/v1/flightcases/operations/"+op.String()+"/resolve", resolve)
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "case@test.invalid", "manager"))
	w := httptest.NewRecorder()
	flightcaseRouter(store).ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, query := range []string{"?page=0", "?per_page=101", "?page=invalid"} {
		store := &flightcaseStoreStub{}
		req := httptest.NewRequest("GET", "/api/v1/flightcases/catalog"+query, nil)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "case@test.invalid", "viewer"))
		w := httptest.NewRecorder()
		flightcaseRouter(store).ServeHTTP(w, req)
		if w.Code != 400 || store.calls != 0 {
			t.Fatal(query, w.Code)
		}
	}
	req = httptest.NewRequest("GET", "/api/v1/flightcases/catalog?page=2&per_page=50", nil)
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "case@test.invalid", "viewer"))
	w = httptest.NewRecorder()
	flightcaseRouter(store).ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"data":[]`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
