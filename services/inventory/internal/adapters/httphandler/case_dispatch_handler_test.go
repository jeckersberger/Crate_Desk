package httphandler

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type dispatchStub struct {
	RentalStore
	CaseDispatchStore
	calls         int
	tenant, actor uuid.UUID
}

func (s *dispatchStub) ExecuteCaseDispatch(_ context.Context, t, a uuid.UUID, _ *uuid.UUID, action string, _ json.RawMessage, _ postgres.RentalVerifier) (*rental.CaseDispatchReceipt, error) {
	s.calls++
	s.tenant = t
	s.actor = a
	return &rental.CaseDispatchReceipt{Action: action, Movements: []rental.CaseDispatchMovement{}}, nil
}
func (s *dispatchStub) ResolveCaseDispatch(_ context.Context, t, a, op uuid.UUID, c rental.CaseDispatchResolve) (*rental.CaseDispatchResolution, error) {
	s.calls++
	s.tenant = t
	s.actor = a
	return &rental.CaseDispatchResolution{OperationID: op, Command: c.Command, Outcome: "cancelled"}, nil
}
func dispatchHTTP(s *dispatchStub) http.Handler {
	identity := func(h http.Handler) http.Handler { return h }
	health := func(http.ResponseWriter, *http.Request) {}
	return NewRouter(nil, nil, nil, nil, nil, nil, nil, nil, health, health, testutil.TestJWTMiddleware(), identity, identity, identity, NewRentalHandler(s, "", ""))
}
func TestCaseDispatchHTTPStrictWireRolesAndScope(t *testing.T) {
	tenant, actor, id := uuid.New(), uuid.New(), uuid.New()
	c := rental.CaseDispatchCreate{OperationID: uuid.New(), CaseID: uuid.New(), ProjectID: uuid.New(), ExpectedCaseRevision: 1, Lines: []rental.CaseDispatchPlanLine{{EquipmentID: uuid.New(), AllocationID: uuid.New(), Quantity: 2}}, Notes: "synthetic"}
	raw, _ := json.Marshal(c)
	valid := string(raw)
	for _, tc := range []struct {
		name, body string
		code       int
	}{{"valid", valid, 200}, {"missing-source", strings.Replace(valid, `,"from_location_id":null`, "", 1), 400}, {"null-quantity", strings.Replace(valid, `"quantity":2`, `"quantity":null`, 1), 400}, {"nested-duplicate", strings.Replace(valid, `"quantity":2`, `"quantity":2,"quantity":3`, 1), 400}, {"unknown-nested", strings.Replace(valid, `"quantity":2`, `"quantity":2,"case_id":"fake"`, 1), 400}, {"float", strings.Replace(valid, `"quantity":2`, `"quantity":2.5`, 1), 400}, {"trailing", valid + `{}`, 400}, {"emptylines", strings.Replace(valid, string(mustJSON(c.Lines)), `[]`, 1), 400}, {"null-policyrevision", strings.Replace(valid, `"expected_policy_revision":0`, `"expected_policy_revision":null`, 1), 400}} {
		t.Run(tc.name, func(t *testing.T) {
			s := &dispatchStub{}
			req := httptest.NewRequest("POST", "/api/v1/flightcase-dispatches/create-commands", strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "synthetic@test.invalid", "manager"))
			req.Header.Set("X-Tenant-ID", uuid.NewString())
			w := httptest.NewRecorder()
			dispatchHTTP(s).ServeHTTP(w, req)
			if w.Code != tc.code {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
			if tc.code == 200 && (s.tenant != tenant || s.actor != actor || w.Header().Get("Cache-Control") != "no-store") {
				t.Fatal("scope/cache violation")
			}
			if tc.code != 200 && s.calls != 0 {
				t.Fatal("invalid request reached store")
			}
		})
	}
	for _, role := range []string{"", "viewer", "user", "manager", "admin"} {
		for _, action := range []string{"create", "prepare"} {
			s := &dispatchStub{}
			body, path := valid, "/api/v1/flightcase-dispatches/create-commands"
			if action == "prepare" {
				body = string(mustJSON(rental.CaseDispatchCommand{OperationID: uuid.New(), Action: action, ExpectedRevision: 1}))
				path = "/api/v1/flightcase-dispatches/" + id.String() + "/commands"
			}
			req := httptest.NewRequest("POST", path, strings.NewReader(body))
			if role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@test.invalid", role))
			}
			w := httptest.NewRecorder()
			dispatchHTTP(s).ServeHTTP(w, req)
			want := 200
			if role == "" {
				want = 401
			} else if role == "viewer" || role == "user" && action == "create" {
				want = 403
			}
			if w.Code != want {
				t.Fatalf("%s %s got%d", role, action, w.Code)
			}
		}
	}
}
func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
func TestCaseDispatchActionShapeAndResolver(t *testing.T) {
	id := uuid.New()
	c := rental.CaseDispatchCommand{OperationID: uuid.New(), Action: "return", ExpectedRevision: 1, Returns: []rental.CaseDispatchReturn{}, ExpectedStockRevisions: []rental.TransferStockRevision{}}
	yes := true
	c.ContainerReturned = &yes
	raw := mustJSON(c)
	if validateDispatchJSON("return", raw) != nil {
		t.Fatal("explicit empty arrays lost")
	}
	for _, raw := range []string{strings.Replace(string(raw), `"returns":[]`, `"returns":null`, 1), strings.Replace(string(raw), `"container_returned":true`, `"container_returned":null`, 1), strings.Replace(string(raw), `"returns":[]`, `"returns":[],"notes":"ignored"`, 1)} {
		if validateDispatchJSON("return", []byte(raw)) == nil {
			t.Fatal("invalid return accepted", raw)
		}
	}
	s := &dispatchStub{}
	request := rental.CaseDispatchResolve{TargetID: &id, Action: "return", Command: raw}
	req := testutil.NewJSONRequest("POST", "/api/v1/flightcase-dispatches/operations/"+c.OperationID.String()+"/resolve", request)
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "test@test.invalid", "user"))
	w := httptest.NewRecorder()
	dispatchHTTP(s).ServeHTTP(w, req)
	if w.Code != 200 || s.calls != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
}
