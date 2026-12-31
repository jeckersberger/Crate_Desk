package httphandler

import (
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

type transferStoreStub struct {
	calls         int
	tenant, actor uuid.UUID
}

func (s *transferStoreStub) CreateTransfer(_ context.Context, tenant, actor uuid.UUID, c rental.TransferCreate, _ postgres.RentalVerifier) (*rental.TransferResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.TransferResult{OperationID: c.OperationID}, nil
}
func (s *transferStoreStub) ExecuteTransfer(_ context.Context, tenant, actor, id uuid.UUID, c rental.TransferCommand, _ postgres.RentalVerifier) (*rental.TransferResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &rental.TransferResult{OperationID: c.OperationID, TransferID: id}, nil
}
func (s *transferStoreStub) TransferDetail(context.Context, uuid.UUID, uuid.UUID) (*rental.TransferDetail, error) {
	s.calls++
	return &rental.TransferDetail{}, nil
}
func (s *transferStoreStub) ListTransfers(context.Context, uuid.UUID, int, int) ([]rental.TransferHeader, int64, error) {
	s.calls++
	return []rental.TransferHeader{}, 0, nil
}
func (s *transferStoreStub) TransferHistory(context.Context, uuid.UUID, uuid.UUID, int, int) ([]rental.TransferResult, int64, error) {
	s.calls++
	return []rental.TransferResult{}, 0, nil
}
func transferHTTPRouter(s TransferStore) *chi.Mux {
	h := &TransferHandler{store: s, references: NewRentalHandler(nil, "", "")}
	r := chi.NewRouter()
	r.Use(testutil.TestJWTMiddleware())
	r.Post("/api/v1/stock-transfers", h.Create)
	r.Get("/api/v1/stock-transfers", h.List)
	r.Get("/api/v1/stock-transfers/{id}", h.Detail)
	r.Get("/api/v1/stock-transfers/{id}/history", h.History)
	r.Post("/api/v1/stock-transfers/{id}/commands", h.Command)
	return r
}
func TestTransferHTTPRolesAndIdentity(t *testing.T) {
	tenant, actor, equipment, id := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, role := range []string{"", "viewer", "user", "manager", "admin"} {
		for _, action := range []string{"create", "dispatch", "receive", "return_to_source", "resolve_loss", "cancel"} {
			t.Run(role+"/"+action, func(t *testing.T) {
				store := &transferStoreStub{}
				path := "/api/v1/stock-transfers/" + id.String() + "/commands"
				body := map[string]any{"operation_id": uuid.New(), "action": action, "expected_revision": 1, "reason": "Verified"}
				if action == "create" {
					path = "/api/v1/stock-transfers"
					body = map[string]any{"operation_id": uuid.New(), "items": []any{map[string]any{"equipment_id": equipment, "from_location_id": uuid.New(), "to_location_id": uuid.New(), "stock_class": "available", "quantity": 1}}}
				} else if action != "cancel" {
					body["expected_stock_revisions"] = []any{map[string]any{"equipment_id": equipment, "expected_revision": 0}}
					if action == "resolve_loss" {
						body["items"] = []any{map[string]any{"line_id": uuid.New(), "quantity": 1}}
					} else if action != "dispatch" {
						body["items"] = []any{map[string]any{"line_id": uuid.New(), "quantity_available": 1, "quantity_blocked": 0}}
					}
				}
				req := testutil.NewJSONRequest("POST", path, body)
				if role != "" {
					req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "transfer@test.invalid", role))
				}
				req.Header.Set("X-Tenant-ID", uuid.NewString())
				w := httptest.NewRecorder()
				transferHTTPRouter(store).ServeHTTP(w, req)
				want := 403
				if role == "" {
					want = 401
				} else if role == "admin" || role == "manager" || (role == "user" && (action == "dispatch" || action == "receive" || action == "return_to_source")) {
					want = 200
					if action == "create" {
						want = 201
					}
				}
				if w.Code != want {
					t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
				}
				if want < 300 && (store.calls != 1 || store.tenant != tenant || store.actor != actor) {
					t.Fatal("trusted JWT identity not propagated")
				}
				if want >= 400 && store.calls != 0 {
					t.Fatal("unauthorized operation reached authority")
				}
			})
		}
	}
}
func TestTransferHTTPRejectsAmbiguousNestedFields(t *testing.T) {
	eq, line := uuid.NewString(), uuid.NewString()
	body := `{"operation_id":"` + uuid.NewString() + `","action":"receive","expected_revision":1,"reason":"Verified","expected_stock_revisions":[{"equipment_id":"` + eq + `","expected_revision":0}],"items":[{"line_id":"` + line + `","quantity_available":1,"quantity_blocked":0}]}`
	invalid := []string{
		strings.Replace(body, `"quantity_available":1`, `"quantity_available":1,"quantity_available":2`, 1),
		strings.Replace(body, `"quantity_available":1`, `"quantity_available":null`, 1),
		strings.Replace(body, `"quantity_available":1`, `"quantity_available":1.5`, 1),
		strings.Replace(body, `"quantity_available":1`, `"quantity_available":2147483648`, 1),
		strings.Replace(body, `"quantity_available":1`, `"quantity_available":-1`, 1),
		strings.Replace(body, `"quantity_available":1,`, "", 1),
		strings.Replace(body, `"quantity_blocked":0`, `"quantity_blocked":0,"quantity":1`, 1),
		strings.Replace(body, `"expected_revision":0`, `"expected_revision":null`, 1),
		strings.Replace(body, `"expected_revision":0`, `"expected_revision":0,"expected_revision":1`, 1),
		strings.Replace(body, `"expected_revision":0`, `"expected_revision":0,"unknown":1`, 1),
		strings.Replace(body, `"action":"receive"`, `"action":"cancel"`, 1), body + `{}`, strings.Repeat(" ", 65537) + body,
	}
	for _, raw := range invalid {
		store := &transferStoreStub{}
		req := httptest.NewRequest("POST", "/api/v1/stock-transfers/"+uuid.NewString()+"/commands", strings.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "transfer@test.invalid", "manager"))
		w := httptest.NewRecorder()
		transferHTTPRouter(store).ServeHTTP(w, req)
		if w.Code != 400 || store.calls != 0 {
			t.Fatalf("invalid command accepted %d: %.180s", w.Code, raw)
		}
	}
	var command rental.TransferCommand
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	req.Header.Set("Idempotency-Key", uuid.NewString())
	if _, err := decodeTransferBody(req, &command); err == nil {
		t.Fatal("mismatched operation header accepted")
	}
	// Plan selectors are mandatory named UUIDs; null cannot mean unassigned.
	valid := map[string]any{"operation_id": uuid.New(), "items": []any{map[string]any{"equipment_id": eq, "from_location_id": nil, "to_location_id": uuid.New(), "stock_class": "available", "quantity": 1}}}
	raw, _ := json.Marshal(valid)
	var create rental.TransferCreate
	if _, err := decodeTransferBody(httptest.NewRequest("POST", "/", strings.NewReader(string(raw))), &create); err == nil {
		t.Fatal("null plan source accepted")
	}
}
