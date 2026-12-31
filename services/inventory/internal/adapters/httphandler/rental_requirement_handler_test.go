package httphandler_test

import (
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func TestRentalRequirementHTTPAuthorizationAndStrictDTO(t *testing.T) {
	tenant, actor := uuid.New(), uuid.New()
	for _, tc := range []struct {
		role  string
		extra bool
		want  int
	}{{"", false, 401}, {"user", false, 403}, {"viewer", false, 403}, {"manager", false, 200}, {"admin", false, 200}, {"admin", true, 400}} {
		t.Run(tc.role+strconv.Itoa(tc.want), func(t *testing.T) {
			store := &rentalStoreStub{}
			router := rentalRouter(store, "", "")
			body := map[string]any{"operation_id": uuid.New(), "requirement_id": uuid.New(), "project_id": uuid.New(), "equipment_id": uuid.New(), "kind": rental.RequirementReservation, "status": rental.RequirementPending, "quantity": 1, "starts_at": time.Now().UTC(), "ends_at": time.Now().UTC().Add(time.Hour), "expected_revision": 0}
			if tc.extra {
				body["tenant_id"] = uuid.New()
			}
			request := testutil.NewJSONRequest("POST", "/api/v1/rental/requirement-commands", body)
			if tc.role != "" {
				request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "test@example.invalid", tc.role))
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, request)
			if w.Code != tc.want {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 && (store.tenant != tenant || store.actor != actor) {
				t.Fatal("requirement accepted untrusted actor or tenant")
			}
			if tc.want != 200 && store.calls != 0 {
				t.Fatal("unauthorized requirement reached repository")
			}
		})
	}
}
