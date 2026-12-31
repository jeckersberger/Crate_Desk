package httphandler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type accessoryStoreStub struct {
	rentalStoreStub
	calls         []string
	seen          uuid.UUID
	owner, member uuid.UUID
	wanted        domain.AccessoryRequest
}

func (s *accessoryStoreStub) call(name string, tenant, equipment uuid.UUID) {
	s.calls, s.seen, s.owner = append(s.calls, name), tenant, equipment
}
func (s *accessoryStoreStub) Accessories(_ context.Context, tenant, equipment uuid.UUID) ([]domain.Accessory, error) {
	s.call("list", tenant, equipment)
	return []domain.Accessory{}, nil
}
func (s *accessoryStoreStub) OfferedAccessories(_ context.Context, tenant, equipment uuid.UUID) ([]domain.Accessory, error) {
	s.call("offer", tenant, equipment)
	return []domain.Accessory{}, nil
}
func (s *accessoryStoreStub) SetAccessory(_ context.Context, tenant, _, equipment, accessory uuid.UUID, wanted domain.AccessoryRequest) error {
	s.call("set", tenant, equipment)
	s.member, s.wanted = accessory, wanted
	return nil
}
func (s *accessoryStoreStub) RemoveAccessory(_ context.Context, tenant, _, equipment, accessory uuid.UUID) error {
	s.call("remove", tenant, equipment)
	s.member = accessory
	return nil
}

func TestAccessoryRoutesRolesAndTenant(t *testing.T) {
	tenant, equipment, accessory := uuid.New(), uuid.New(), uuid.New()
	path := "/api/v1/equipment/" + equipment.String() + "/accessories"
	pass := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }
	send := func(role, method, target string, body any) (*accessoryStoreStub, int) {
		store := &accessoryStoreStub{}
		router := httphandler.NewRouter(nil, nil, nil, nil, nil, nil, nil, nil, health, health, testutil.TestJWTMiddleware(), pass, pass, pass, httphandler.NewRentalHandler(store, "", ""))
		req := testutil.NewJSONRequest(method, target, body)
		if role != "" {
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "test@example.invalid", role))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return store, w.Code
	}
	body := map[string]any{"quantity": 2, "required": true}
	member := path + "/" + accessory.String()
	for role, codes := range map[string][2]int{"": {401, 401}, "viewer": {200, 403}, "user": {200, 403}, "manager": {200, 200}, "admin": {200, 200}} {
		for target, call := range map[string]string{path: "list", path + "/offer": "offer"} {
			if store, code := send(role, "GET", target, nil); code != codes[0] || code == 200 && (!slices.Equal(store.calls, []string{call}) || store.seen != tenant || store.owner != equipment) {
				t.Errorf("%q GET %s: %d %+v", role, target, code, store.calls)
			}
		}
		for method, call := range map[string]string{"PUT": "set", "DELETE": "remove"} {
			store, code := send(role, method, member, body)
			if code != codes[1] || code != 200 && len(store.calls) != 0 || code == 200 && (!slices.Equal(store.calls, []string{call, "list"}) || store.member != accessory || store.seen != tenant) {
				t.Errorf("%q %s: %d %+v", role, method, code, store.calls)
			}
			if code == 200 && method == "PUT" && store.wanted != (domain.AccessoryRequest{Quantity: 2, Required: true}) {
				t.Errorf("wanted %+v", store.wanted)
			}
		}
	}
	for target, bad := range map[string]any{member: map[string]any{"quantity": "2"}, path + "/keine-id": body} {
		if store, code := send("admin", "PUT", target, bad); code != 400 || len(store.calls) != 0 {
			t.Errorf("%s: %d %v", target, code, store.calls)
		}
	}
}
