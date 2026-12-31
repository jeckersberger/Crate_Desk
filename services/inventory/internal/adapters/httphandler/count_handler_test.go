package httphandler

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"net/http/httptest"
	"strings"
	"testing"
)

type countStoreStub struct {
	calls         int
	tenant, actor uuid.UUID
}

func (s *countStoreStub) ResolveCount(_ context.Context, tenant, actor, op uuid.UUID, request rental.CountResolve) (*rental.CountResolution, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.CountResolution{OperationID: op, TenantID: tenant, ActorID: actor}, nil
}

func (s *countStoreStub) CreateCount(_ context.Context, tenant, actor uuid.UUID, c rental.CountCreate, _ postgres.RentalVerifier) (*rental.CountResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.CountResult{OperationID: c.OperationID}, nil
}
func (s *countStoreStub) ExecuteCount(_ context.Context, tenant, actor, id uuid.UUID, c rental.CountCommand, _ postgres.RentalVerifier) (*rental.CountResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.CountResult{OperationID: c.OperationID, CountID: id}, nil
}
func (s *countStoreStub) CountDetail(_ context.Context, tenant, id uuid.UUID) (*rental.CountDetail, error) {
	s.calls++
	s.tenant = tenant
	return &rental.CountDetail{}, nil
}
func (s *countStoreStub) ListCounts(_ context.Context, tenant uuid.UUID, page, perPage int) ([]rental.CountHeader, int64, error) {
	s.calls++
	s.tenant = tenant
	return []rental.CountHeader{}, 0, nil
}
func countHTTPRouter(store CountStore) *chi.Mux {
	h := &CountHandler{store: store, references: NewRentalHandler(nil, "", "")}
	router := chi.NewRouter()
	router.Use(testutil.TestJWTMiddleware())
	router.Post("/api/v1/stock-counts", h.Create)
	router.Get("/api/v1/stock-counts", h.List)
	router.Get("/api/v1/stock-counts/{id}", h.Detail)
	router.Post("/api/v1/stock-counts/{id}/commands", h.Command)
	router.Post("/api/v1/stock-counts/operations/{operation_id}/resolve", h.Resolve)
	return router
}
func TestCountHTTPRolesAndTrustedIdentity(t *testing.T) {
	tenant, actor, count, equipment := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, role := range []string{"", "viewer", "user", "manager", "admin"} {
		for _, action := range []string{"create", "measure", "include_equipment", "recount_equipment", "complete", "cancel"} {
			t.Run(role+"/"+action, func(t *testing.T) {
				store := &countStoreStub{}
				router := countHTTPRouter(store)
				path := "/api/v1/stock-counts/" + count.String() + "/commands"
				body := map[string]any{"operation_id": uuid.New(), "action": action, "expected_revision": 1}
				switch action {
				case "create":
					path = "/api/v1/stock-counts"
					body = map[string]any{"operation_id": uuid.New(), "location_ids": []any{nil}}
				case "measure":
					body["equipment_id"] = equipment
					body["location_id"] = nil
					body["measured_available"] = 0
					body["measured_blocked"] = 0
				case "include_equipment", "recount_equipment":
					body["equipment_id"] = equipment
				default:
					body["reason"] = "Reviewed"
				}
				req := testutil.NewJSONRequest("POST", path, body)
				if role != "" {
					req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "count@test.invalid", role))
				}
				req.Header.Set("X-Tenant-ID", uuid.NewString())
				want := 403
				if role == "" {
					want = 401
				} else if role == "admin" || role == "manager" || (role == "user" && action == "measure") {
					want = 200
					if action == "create" {
						want = 201
					}
				}
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, req)
				if recorder.Code != want {
					t.Fatalf("status %d != %d: %s", recorder.Code, want, recorder.Body.String())
				}
				if want < 300 && (store.calls != 1 || store.tenant != tenant || store.actor != actor) {
					t.Fatal("untrusted identity reached authority")
				}
				if want >= 400 && store.calls != 0 {
					t.Fatal("unauthorized request reached authority")
				}
			})
		}
	}
}
func TestCountHTTPStrictExplicitMeasurementAndScope(t *testing.T) {
	tenant, actor, count, equipment := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	base := map[string]any{"operation_id": uuid.NewString(), "action": "measure", "expected_revision": 1, "equipment_id": equipment.String(), "location_id": nil, "measured_available": 0, "measured_blocked": 0}
	raw, _ := json.Marshal(base)
	mutations := []func(map[string]any){
		func(m map[string]any) { delete(m, "location_id") }, func(m map[string]any) { delete(m, "measured_available") },
		func(m map[string]any) { m["measured_available"] = nil }, func(m map[string]any) { m["measured_blocked"] = -1 },
		func(m map[string]any) { m["measured_available"] = 2147483648 }, func(m map[string]any) { m["measured_available"] = 0.5 },
		func(m map[string]any) { m["location_id"] = uuid.Nil.String() }, func(m map[string]any) { m["equipment_id"] = uuid.Nil.String() },
		func(m map[string]any) { m["action"] = "complete"; m["reason"] = "Reviewed" }, func(m map[string]any) { m["expected_revision"] = 0 },
		func(m map[string]any) { m["unexpected"] = true },
	}
	for _, mutate := range mutations {
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mutate(body)
		store := &countStoreStub{}
		req := testutil.NewJSONRequest("POST", "/api/v1/stock-counts/"+count.String()+"/commands", body)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "count@test.invalid", "manager"))
		recorder := httptest.NewRecorder()
		countHTTPRouter(store).ServeHTTP(recorder, req)
		if recorder.Code != 400 || store.calls != 0 {
			t.Fatalf("invalid measurement accepted: %v %d", body, recorder.Code)
		}
	}
	for _, body := range []string{
		`{"operation_id":"` + uuid.NewString() + `","location_ids":[]}`,
		`{"operation_id":"` + uuid.NewString() + `","location_ids":[null,null]}`,
		`{"operation_id":"` + uuid.NewString() + `","location_ids":[null],"equipment_ids":[]}`,
		`{"operation_id":"` + uuid.NewString() + `","location_ids":[null],"equipment_ids":null}`,
		`{"operation_id":"` + uuid.NewString() + `","location_ids":[null],"tenant_id":"` + tenant.String() + `"}`,
	} {
		store := &countStoreStub{}
		req := httptest.NewRequest("POST", "/api/v1/stock-counts", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "count@test.invalid", "manager"))
		recorder := httptest.NewRecorder()
		countHTTPRouter(store).ServeHTTP(recorder, req)
		if recorder.Code != 400 || store.calls != 0 {
			t.Fatal("invalid create accepted", body)
		}
	}
	var c rental.CountCommand
	duplicate := bytes.Replace(raw, []byte(`"measured_available":0`), []byte(`"measured_available":0,"measured_available":4`), 1)
	if _, err := decodeCountBody(httptest.NewRequest("POST", "/", bytes.NewReader(duplicate)), &c); err == nil {
		t.Fatal("duplicate command fields accepted")
	}
	req := httptest.NewRequest("POST", "/", bytes.NewReader(raw))
	req.Header.Set("Idempotency-Key", uuid.NewString())
	if _, err := decodeCountBody(req, &c); err == nil {
		t.Fatal("mismatched idempotency key accepted")
	}
}
