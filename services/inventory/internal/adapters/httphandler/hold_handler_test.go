package httphandler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type holdStoreStub struct {
	rentalStoreStub
	calls          []string
	wanted         domain.HoldRequest
	holdTenant, by uuid.UUID
	equipment, ref uuid.UUID
	released       bool
	page, perPage  int
}

func (s *holdStoreStub) Holds(_ context.Context, tenant, equipment uuid.UUID, released bool) ([]domain.EquipmentHold, error) {
	s.calls, s.holdTenant, s.equipment, s.released = append(s.calls, "list"), tenant, equipment, released
	return []domain.EquipmentHold{}, nil
}
func (s *holdStoreStub) HoldHistory(_ context.Context, tenant, equipment uuid.UUID, page, perPage int) ([]domain.HoldEvent, int64, error) {
	s.calls, s.holdTenant, s.equipment, s.page, s.perPage = append(s.calls, "history"), tenant, equipment, page, perPage
	return []domain.HoldEvent{}, 0, nil
}
func (s *holdStoreStub) SetHold(_ context.Context, tenant, actor, equipment, reference uuid.UUID, wanted domain.HoldRequest) (*domain.EquipmentHold, error) {
	s.calls, s.holdTenant, s.by, s.equipment, s.ref, s.wanted = append(s.calls, "set"), tenant, actor, equipment, reference, wanted
	return &domain.EquipmentHold{EquipmentID: equipment, ReferenceID: reference, Active: true}, nil
}
func (s *holdStoreStub) ReleaseHold(_ context.Context, tenant, actor, equipment, reference uuid.UUID) (*domain.EquipmentHold, error) {
	s.calls, s.holdTenant, s.by, s.equipment, s.ref = append(s.calls, "release"), tenant, actor, equipment, reference
	return &domain.EquipmentHold{EquipmentID: equipment, ReferenceID: reference}, nil
}

func (s *holdStoreStub) OpenDamages(_ context.Context, tenant uuid.UUID) ([]domain.OpenDamage, error) {
	s.calls, s.holdTenant = append(s.calls, "damages"), tenant
	return []domain.OpenDamage{}, nil
}

func TestHoldRoutesRolesAndTenant(t *testing.T) {
	tenant, actor, id, reference := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	path := "/api/v1/equipment/" + id.String() + "/holds"
	pass := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }
	send := func(store *holdStoreStub, role, method, target string, body any) int {
		router := httphandler.NewRouter(nil, nil, nil, nil, nil, nil, nil, nil, health, health, testutil.TestJWTMiddleware(), pass, pass, pass, httphandler.NewRentalHandler(store, "", ""))
		req := testutil.NewJSONRequest(method, target, body)
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		if role != "" {
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", role))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	body := map[string]any{"source": "echeck", "quantity": 2, "reason": "Schutzleiter"}
	for role, want := range map[string]int{"": 401, "user": 403, "viewer": 403, "manager": 200, "admin": 200} {
		for _, method := range []string{"PUT", "DELETE"} {
			store := &holdStoreStub{}
			if got := send(store, role, method, path+"/"+reference.String(), body); got != want {
				t.Fatalf("%s as %q: %d", method, role, got)
			}
			if want != 200 && len(store.calls) != 0 {
				t.Fatalf("%s as %q reached the store", method, role)
			}
			if want == 200 && (store.holdTenant != tenant || store.by != actor || store.equipment != id || store.ref != reference) {
				t.Fatalf("identity not taken from the token: %+v", store)
			}
			if want == 200 && method == "PUT" && (store.wanted.Source != "echeck" || *store.wanted.Quantity != 2 || store.wanted.Reason != "Schutzleiter") {
				t.Fatalf("body: %+v", store.wanted)
			}
		}
	}
	store := &holdStoreStub{}
	if send(store, "viewer", "GET", path+"?include_released=true", nil) != 200 || !store.released || store.holdTenant != tenant {
		t.Fatalf("list: %+v", store)
	}
	store = &holdStoreStub{}
	if send(store, "viewer", "GET", path+"/history?page=2&per_page=10", nil) != 200 || len(store.calls) != 1 || store.calls[0] != "history" || store.holdTenant != tenant || store.equipment != id || store.page != 2 || store.perPage != 10 {
		t.Fatalf("history: %+v", store)
	}
	store = &holdStoreStub{}
	if send(store, "", "GET", "/api/v1/equipment/damages", nil) != 401 || send(store, "viewer", "GET", "/api/v1/equipment/damages", nil) != 200 || len(store.calls) != 1 || store.calls[0] != "damages" || store.holdTenant != tenant {
		t.Fatalf("damages: %+v", store)
	}
	for _, target := range []string{path + "/no-uuid", path + "/" + uuid.Nil.String()} {
		if send(store, "admin", "PUT", target, body) != 400 {
			t.Fatal("accepted", target)
		}
	}
	if send(store, "admin", "PUT", path+"/"+reference.String(), map[string]any{"source": "echeck", "extra": 1}) != 400 {
		t.Fatal("accepted unknown field")
	}
}
