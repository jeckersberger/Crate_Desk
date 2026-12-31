package httphandler_test

import (
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type stockStoreStub struct {
	rentalStoreStub
	stockCalls int
	equipment  uuid.UUID
	command    rental.StockCommand
	err        error
}

func (s *stockStoreStub) Stock(_ context.Context, tenant, id uuid.UUID) (*rental.StockSnapshot, error) {
	s.stockCalls++
	s.tenant = tenant
	s.equipment = id
	return &rental.StockSnapshot{EquipmentID: id, Conflicts: []rental.StockConflict{}}, s.err
}
func (s *stockStoreStub) ExecuteStock(_ context.Context, tenant, actor, id uuid.UUID, c rental.StockCommand) (*rental.StockResult, error) {
	s.stockCalls++
	s.tenant = tenant
	s.actor = actor
	s.equipment = id
	s.command = c
	return &rental.StockResult{OperationID: c.OperationID, Action: c.Action, ActorID: actor, Reason: c.Reason, AcceptedAt: time.Now()}, s.err
}
func (s *stockStoreStub) StockHistory(_ context.Context, tenant, id uuid.UUID) ([]rental.StockHistoryEntry, error) {
	s.stockCalls++
	s.tenant = tenant
	s.equipment = id
	return []rental.StockHistoryEntry{}, s.err
}
func stockHTTPRouter(store *stockStoreStub) http.Handler {
	passthrough := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }
	return httphandler.NewRouter(nil, nil, nil, nil, nil, nil, nil, nil, health, health, testutil.TestJWTMiddleware(), passthrough, passthrough, passthrough, httphandler.NewRentalHandler(store, "", ""))
}
func TestStockHTTPProductionRoutingRolesAndTenant(t *testing.T) {
	tenant, actor, id := uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		role string
		want int
	}{{"", 401}, {"user", 403}, {"finance", 403}, {"manager", 200}, {"admin", 200}} {
		t.Run(tc.role, func(t *testing.T) {
			s := &stockStoreStub{}
			router := stockHTTPRouter(s)
			op := uuid.New()
			req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+id.String()+"/stock-commands", map[string]any{"action": "reconcile_stock", "expected_revision": 0, "reason": "Inspected", "quantity_total": 0, "quantity_available": 0, "quantity_blocked": 0, "condition": "operational", "service_state": "ready"})
			req.Header.Set("Idempotency-Key", op.String())
			req.Header.Set("X-Tenant-ID", uuid.NewString())
			if tc.role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", tc.role))
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 {
				if s.tenant != tenant || s.actor != actor || s.equipment != id || s.command.OperationID != op {
					t.Fatal("untrusted identity/operation")
				}
			} else if s.stockCalls != 0 {
				t.Fatal("forbidden write called store")
			}
		})
	}
	for _, path := range []string{"stock", "stock-history"} {
		s := &stockStoreStub{}
		router := stockHTTPRouter(s)
		req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+id.String()+"/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", "user"))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 || s.stockCalls != 1 || s.tenant != tenant || s.equipment != id {
			t.Fatalf("GET route %s failed %d", path, w.Code)
		}
	}
}
func TestStockHTTPRejectsAmbiguousOrMissingFieldsBeforeStore(t *testing.T) {
	for name, body := range map[string]string{
		"oversized_trailing": `{ "action":"release_repaired","reason":"checked","expected_revision":0,"quantity":1}` + strings.Repeat(" ", 16385) + `{}`,
		"missing_revision":   `{"action":"release_repaired","reason":"checked","quantity":1}`,
		"null_revision":      `{"action":"release_repaired","reason":"checked","quantity":1,"expected_revision":null}`,
		"missing_quantity":   `{"action":"release_repaired","reason":"checked","expected_revision":0}`,
		"zero_repair":        `{"action":"release_repaired","reason":"checked","expected_revision":0,"quantity":0}`,
		"negative":           `{"action":"release_repaired","reason":"checked","expected_revision":0,"quantity":-1}`,
		"overflow":           `{"action":"release_repaired","reason":"checked","expected_revision":0,"quantity":2147483648}`,
		"unknown":            `{"action":"release_repaired","reason":"checked","expected_revision":0,"quantity":1,"tenant_id":"ignored"}`,
		"cross_action":       `{"action":"release_repaired","reason":"checked","expected_revision":0,"quantity":1,"condition":null}`,
		"trailing":           `{"action":"release_repaired","reason":"checked","expected_revision":0,"quantity":1} {}`,
		"blank_reason":       `{"action":"release_repaired","reason":" ","expected_revision":0,"quantity":1}`,
		"missing_count":      `{"action":"reconcile_stock","reason":"checked","expected_revision":0,"quantity_total":1,"quantity_available":1,"condition":"operational","service_state":"ready"}`,
		"null_count":         `{"action":"reconcile_stock","reason":"checked","expected_revision":0,"quantity_total":1,"quantity_available":1,"quantity_blocked":null,"condition":"operational","service_state":"ready"}`,
		"damaged_available":  `{"action":"reconcile_stock","reason":"checked","expected_revision":0,"quantity_total":1,"quantity_available":1,"quantity_blocked":0,"condition":"damaged","service_state":"ready"}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := &stockStoreStub{}
			router := stockHTTPRouter(s)
			req := httptest.NewRequest("POST", "/api/v1/equipment/"+uuid.NewString()+"/stock-commands", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "test@example.invalid", "admin"))
			req.Header.Set("Idempotency-Key", uuid.NewString())
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 400 || s.stockCalls != 0 {
				t.Fatalf("invalid body reached store: %d %s", w.Code, w.Body.String())
			}
		})
	}
}
func TestStockHTTPIdempotencyKeyAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name               string
		bodyKey, headerKey uuid.UUID
		want               int
	}{{"missing", uuid.Nil, uuid.Nil, 400}, {"mismatch", uuid.New(), uuid.New(), 400}, {"body", uuid.New(), uuid.Nil, 200}} {
		t.Run(tc.name, func(t *testing.T) {
			s := &stockStoreStub{}
			body := map[string]any{"action": "release_repaired", "expected_revision": 1, "reason": "checked", "quantity": 1}
			if tc.bodyKey != uuid.Nil {
				body["operation_id"] = tc.bodyKey
			}
			req := testutil.NewJSONRequest("POST", "/api/v1/equipment/"+uuid.NewString()+"/stock-commands", body)
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "test@example.invalid", "manager"))
			if tc.headerKey != uuid.Nil {
				req.Header.Set("Idempotency-Key", tc.headerKey.String())
			}
			w := httptest.NewRecorder()
			stockHTTPRouter(s).ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("code %d", w.Code)
			}
		})
	}
	for _, code := range []int{404, 409, 503} {
		s := &stockStoreStub{err: apperrors.New("STOCK_ERROR", "stock unavailable", code)}
		req := testutil.NewJSONRequest("GET", "/api/v1/equipment/"+uuid.NewString()+"/stock", nil)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "test@example.invalid", "admin"))
		w := httptest.NewRecorder()
		stockHTTPRouter(s).ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("error %d became%d", code, w.Code)
		}
	}
}
