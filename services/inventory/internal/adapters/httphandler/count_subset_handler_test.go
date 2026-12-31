package httphandler

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"net/http/httptest"
	"testing"
)

type subsetCountStore struct {
	countStoreStub
	command rental.CountCreate
}

func (s *subsetCountStore) CreateCount(ctx context.Context, tenant, actor uuid.UUID, c rental.CountCreate, v postgres.RentalVerifier) (*rental.CountResult, error) {
	s.command = c
	return s.countStoreStub.CreateCount(ctx, tenant, actor, c, v)
}
func TestCountHTTPExplicitSubsetIsExactAndRejectsMalformedSelection(t *testing.T) {
	tenant, actor, a, b := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, selection := range []any{[]string{a.String(), b.String()}, []string{}, nil, []string{a.String(), a.String()}, []string{uuid.Nil.String()}, []any{nil}, []string{"invalid"}} {
		store := &subsetCountStore{}
		body := map[string]any{"operation_id": uuid.NewString(), "location_ids": []any{nil}, "equipment_ids": selection}
		req := testutil.NewJSONRequest("POST", "/api/v1/stock-counts", body)
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "subset@test.invalid", "manager"))
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		out := httptest.NewRecorder()
		countHTTPRouter(store).ServeHTTP(out, req)
		ids, ok := selection.([]string)
		valid := ok && len(ids) == 2 && ids[0] != ids[1]
		if valid {
			if out.Code != 201 || len(store.command.EquipmentIDs) != 2 || store.command.EquipmentIDs[0] != a || store.command.EquipmentIDs[1] != b || store.tenant != tenant || store.actor != actor {
				t.Fatal("subset transformed or scope untrusted", out.Code)
			}
		} else if out.Code != 400 || store.calls != 0 {
			t.Fatal("invalid subset reached storage", selection, out.Code)
		}
	}
}
