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

type warehouseStoreStub struct {
	RentalStore
	calls         int
	tenant, actor uuid.UUID
	command       rental.WarehouseCommand
}

func (s *warehouseStoreStub) ExecuteWarehouse(_ context.Context, tenant, actor, id uuid.UUID, c rental.WarehouseCommand, _ postgres.RentalVerifier) (*rental.WarehouseReceipt, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	s.command = c
	return &rental.WarehouseReceipt{OperationID: c.OperationID, EquipmentID: id}, nil
}
func (s *warehouseStoreStub) ResolveWarehouse(_ context.Context, tenant, actor, id, op uuid.UUID, c rental.WarehouseResolve) (*rental.WarehouseResolution, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	s.command = c.Command
	return &rental.WarehouseResolution{OperationID: op, EquipmentID: id, Command: c.Command, Outcome: "cancelled"}, nil
}
func (s *warehouseStoreStub) WarehouseHistory(_ context.Context, tenant, id uuid.UUID, page, perPage int) ([]rental.WarehouseReceipt, int64, error) {
	s.calls++
	s.tenant = tenant
	return []rental.WarehouseReceipt{}, 0, nil
}
func warehouseHTTP(s *warehouseStoreStub) http.Handler {
	identity := func(h http.Handler) http.Handler { return h }
	health := func(http.ResponseWriter, *http.Request) {}
	return NewRouter(nil, nil, nil, nil, nil, nil, nil, nil, health, health, testutil.TestJWTMiddleware(), identity, identity, identity, NewRentalHandler(s, "", ""))
}
func TestWarehouseHTTPWireRolesAndScope(t *testing.T) {
	tenant, actor, id := uuid.New(), uuid.New(), uuid.New()
	c := rental.WarehouseCommand{OperationID: uuid.New(), Action: rental.ReceiveStock, ExpectedRevision: 0, Quantity: 1, Condition: "good", Reason: "Synthetic receipt", Reference: ""}
	raw, _ := json.Marshal(c)
	valid := string(raw)
	cases := []struct {
		name, body string
		code       int
	}{
		{"valid", valid, 200}, {"missing-location", strings.Replace(valid, `"location_id":null,`, "", 1), 400}, {"null-qty", strings.Replace(valid, `"quantity":1`, `"quantity":null`, 1), 400},
		{"qty-overflow", strings.Replace(valid, `"quantity":1`, `"quantity":2147483648`, 1), 400}, {"negative-rev", strings.Replace(valid, `"expected_revision":0`, `"expected_revision":-1`, 1), 400},
		{"float", strings.Replace(valid, `"quantity":1`, `"quantity":1.2`, 1), 400}, {"unknown", strings.Replace(valid, `"quantity":1`, `"quantity":1,"actor_id":"fake"`, 1), 400},
		{"duplicate", strings.Replace(valid, `"quantity":1`, `"quantity":1,"quantity":2`, 1), 400}, {"trailing", valid + `{}`, 400},
		{"block-good", strings.Replace(valid, "receive_stock", "block_stock", 1), 400}, {"blank-reason", strings.Replace(valid, "Synthetic receipt", " ", 1), 400},
		{"long-ref", strings.Replace(valid, `"reference":""`, `"reference":"`+strings.Repeat("x", 201)+`"`, 1), 400},
		{"zero-op", strings.Replace(valid, c.OperationID.String(), uuid.Nil.String(), 1), 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, resolve := range []bool{false, true} {
				store := &warehouseStoreStub{}
				path := "/api/v1/equipment/" + id.String() + "/warehouse-commands"
				body := tc.body
				if resolve {
					path = "/api/v1/equipment/" + id.String() + "/warehouse-operations/" + c.OperationID.String() + "/resolve"
					body = `{"command":` + body + `}`
				}
				req := httptest.NewRequest("POST", path, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "warehouse@test.invalid", "user"))
				req.Header.Set("X-Tenant-ID", uuid.NewString())
				w := httptest.NewRecorder()
				warehouseHTTP(store).ServeHTTP(w, req)
				if w.Code != tc.code {
					t.Fatalf("resolve=%v got%d want%d %s", resolve, w.Code, tc.code, w.Body.String())
				}
				if tc.code == 200 {
					if store.tenant != tenant || store.actor != actor || store.command.LocationID != nil || w.Header().Get("Cache-Control") != "no-store" {
						t.Fatal("scope or explicit null lost")
					}
				} else if store.calls != 0 {
					t.Fatal("invalid request reached storage")
				}
			}
		})
	}
	for _, role := range []string{"", "viewer", "user", "manager", "admin"} {
		store := &warehouseStoreStub{}
		req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+id.String()+"/warehouse-commands", c)
		if role != "" {
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "warehouse@test.invalid", role))
		}
		w := httptest.NewRecorder()
		warehouseHTTP(store).ServeHTTP(w, req)
		want := 200
		if role == "" {
			want = 401
		} else if role == "viewer" {
			want = 403
		}
		if w.Code != want {
			t.Fatal(role, w.Code)
		}
	}
	for _, path := range []string{"/warehouse-commands", "/warehouse-operations/" + c.OperationID.String() + "/resolve"} {
		store := &warehouseStoreStub{}
		var body any = c
		if strings.Contains(path, "resolve") {
			body = rental.WarehouseResolve{Command: c}
		}
		req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+id.String()+path, body)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "warehouse@test.invalid", "user"))
		req.Header.Set("Idempotency-Key", uuid.NewString())
		w := httptest.NewRecorder()
		warehouseHTTP(store).ServeHTTP(w, req)
		if w.Code != 400 || store.calls != 0 {
			t.Fatal("header mismatch accepted")
		}
	}
}
func TestWarehouseHTTPHistoryBoundsAndResolveNestedDuplicates(t *testing.T) {
	tenant, actor, id := uuid.New(), uuid.New(), uuid.New()
	for _, query := range []string{"", "?page=0", "?per_page=101", "?page=abc"} {
		store := &warehouseStoreStub{}
		req := httptest.NewRequest("GET", "/api/v1/equipment/"+id.String()+"/warehouse-history"+query, nil)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "warehouse@test.invalid", "viewer"))
		w := httptest.NewRecorder()
		warehouseHTTP(store).ServeHTTP(w, req)
		if query == "" {
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"data":[]`) || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(w.Code, w.Body.String())
			}
		} else if w.Code != 400 || store.calls != 0 {
			t.Fatal("invalid pagination accepted")
		}
	}
	store := &warehouseStoreStub{}
	req := httptest.NewRequest("POST", "/api/v1/equipment/"+id.String()+"/warehouse-operations/"+uuid.NewString()+"/resolve", strings.NewReader(`{"command":{},"command":{}}`))
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "warehouse@test.invalid", "user"))
	w := httptest.NewRecorder()
	warehouseHTTP(store).ServeHTTP(w, req)
	if w.Code != 400 || store.calls != 0 {
		t.Fatal("nested duplicate accepted")
	}
}
