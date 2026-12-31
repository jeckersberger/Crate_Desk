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
	"net/http"
	"net/http/httptest"
	"testing"
)

type locationStoreStub struct {
	calls         int
	tenant, actor uuid.UUID
}

func (s *locationStoreStub) ExecuteLocation(ctx context.Context, tenant, actor, equipment uuid.UUID, c rental.LocationCommand, verify postgres.RentalVerifier) (*rental.LocationResult, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	if c.FromLocationID != nil {
		if err := verify(ctx, "location_source", *c.FromLocationID); err != nil {
			return nil, err
		}
	}
	if c.ToLocationID != nil {
		if err := verify(ctx, "location", *c.ToLocationID); err != nil {
			return nil, err
		}
	}
	return &rental.LocationResult{OperationID: c.OperationID, EquipmentID: equipment}, nil
}
func (s *locationStoreStub) LocationHistory(context.Context, uuid.UUID, uuid.UUID, int) ([]rental.LocationResult, error) {
	return []rental.LocationResult{}, nil
}

func TestLocationHTTPRolesSelectorsAndReferenceOwnership(t *testing.T) {
	tenant, actor, location, equipment := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	zero := int64(0)
	base := rental.LocationCommand{OperationID: uuid.New(), Action: rental.MoveStock, ExpectedRevision: &zero, ToLocationID: &location, Quantity: 1, StockClass: "available", Reason: "Move"}
	for _, tc := range []struct {
		name, role                    string
		active, foreign, source, omit bool
		want                          int
	}{
		{"user", "user", true, false, false, false, 200},
		{"manager", "manager", true, false, false, false, 200},
		{"admin", "admin", true, false, false, false, 200},
		{"viewer", "viewer", true, false, false, false, 403},
		{"missing source", "user", true, false, false, true, 400},
		{"inactive target", "user", false, false, false, false, 409},
		{"inactive source", "user", false, false, true, false, 200},
		{"foreign target", "user", true, true, false, false, 404},
		{"foreign source", "user", true, true, true, false, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := "Bearer " + testutil.MakeTestToken(actor, tenant, "test@example.invalid", tc.role)
			references := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != token || r.URL.Path != "/api/v1/locations/"+location.String() {
					t.Error("invalid reference request")
				}
				owner := tenant
				if tc.foreign {
					owner = uuid.New()
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": location, "tenant_id": owner, "is_active": tc.active}})
			}))
			defer references.Close()
			store := &locationStoreStub{}
			h := &LocationHandler{store: store, references: NewRentalHandler(nil, "", references.URL)}
			router := chi.NewRouter()
			router.Use(testutil.TestJWTMiddleware())
			router.Post("/api/v1/equipment/{id}/location-commands", h.Command)
			command := base
			if tc.source {
				command.FromLocationID = &location
				command.ToLocationID = nil
			}
			raw, _ := json.Marshal(command)
			if tc.omit {
				var fields map[string]any
				_ = json.Unmarshal(raw, &fields)
				delete(fields, "from_location_id")
				raw, _ = json.Marshal(fields)
			}
			req := httptest.NewRequest("POST", "/api/v1/equipment/"+equipment.String()+"/location-commands", bytes.NewReader(raw))
			req.Header.Set("Authorization", token)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			if recorder.Code != tc.want {
				t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
			}
			if tc.want == 200 && (store.tenant != tenant || store.actor != actor) {
				t.Fatal("untrusted actor/tenant")
			}
			if (tc.want == 400 || tc.want == 403) && store.calls != 0 {
				t.Fatal("invalid request reached authority")
			}
		})
	}
}

func TestLocationDecoderRejectsMalformedCommands(t *testing.T) {
	revision := int64(0)
	location := uuid.New()
	base := rental.LocationCommand{OperationID: uuid.New(), Action: rental.MoveStock, ExpectedRevision: &revision, ToLocationID: &location, Quantity: 1, StockClass: "blocked", Reason: "Move"}
	raw, _ := json.Marshal(base)
	for _, mutate := range []func(map[string]any){
		func(m map[string]any) { delete(m, "to_location_id") }, func(m map[string]any) { m["quantity"] = 0 },
		func(m map[string]any) { m["quantity"] = 1.5 }, func(m map[string]any) { m["reason"] = " " },
		func(m map[string]any) { m["stock_class"] = "outstanding" }, func(m map[string]any) { m["from_location_id"] = location.String() },
		func(m map[string]any) { m["to_location_id"] = nil }, func(m map[string]any) { m["expected_revision"] = nil },
		func(m map[string]any) { m["from_location_id"] = uuid.Nil.String() }, func(m map[string]any) { m["unexpected"] = true },
	} {
		var fields map[string]any
		_ = json.Unmarshal(raw, &fields)
		mutate(fields)
		input, _ := json.Marshal(fields)
		if _, err := decodeLocationCommand(httptest.NewRequest("POST", "/", bytes.NewReader(input))); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
	req := httptest.NewRequest("POST", "/", bytes.NewReader(raw))
	req.Header.Set("Idempotency-Key", uuid.NewString())
	if _, err := decodeLocationCommand(req); err == nil {
		t.Fatal("mismatched idempotency key accepted")
	}
}
