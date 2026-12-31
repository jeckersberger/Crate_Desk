package httphandler

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCountResolveRolesScopeAndStrictBody(t *testing.T) {
	tenant, actor, op, id, equipment := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	create := `{"operation_id":"` + op.String() + `","location_ids":[null]}`
	measure := `{"operation_id":"` + op.String() + `","action":"measure","expected_revision":1,"equipment_id":"` + equipment.String() + `","location_id":null,"measured_available":0,"measured_blocked":0}`
	for _, role := range []string{"", "viewer", "user", "manager", "admin"} {
		for _, isCreate := range []bool{true, false} {
			countID := "null"
			command := create
			if !isCreate {
				countID = `"` + id.String() + `"`
				command = measure
			}
			body := `{"count_id":` + countID + `,"command":` + command + `}`
			store := &countStoreStub{}
			req := httptest.NewRequest("POST", "/api/v1/stock-counts/operations/"+op.String()+"/resolve", strings.NewReader(body))
			if role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "a@test.invalid", role))
			}
			req.Header.Set("X-Tenant-ID", uuid.NewString())
			out := httptest.NewRecorder()
			countHTTPRouter(store).ServeHTTP(out, req)
			if role != "" && out.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("resolution response can be cached")
			}
			want := 403
			if role == "" {
				want = 401
			} else if role == "manager" || role == "admin" || role == "user" && !isCreate {
				want = 200
			}
			if out.Code != want {
				t.Fatalf("%s create=%v status=%d: %s", role, isCreate, out.Code, out.Body.String())
			}
			if want == 200 && (store.actor != actor || store.tenant != tenant) {
				t.Fatal("untrusted scope")
			}
		}
	}
	valid := `{"count_id":"` + id.String() + `","command":` + measure + `}`
	for _, body := range []string{`{}`, `{"count_id":null,"command":null}`, strings.Replace(valid, `"command":`, `"unknown":1,"command":`, 1), strings.Replace(valid, `"action":"measure"`, `"action":"measure","action":"measure"`, 1), strings.Replace(valid, `"expected_revision":1`, `"expected_revision":null`, 1), strings.Replace(valid, `"location_id":null,`, "", 1), strings.Replace(valid, op.String(), uuid.NewString(), 1), valid + `{}`, strings.Replace(valid, `"measured_available":0`, `"measured_available":0.5`, 1), strings.Replace(valid, `"count_id":`, `"count_id":null,"count_id":`, 1)} {
		store := &countStoreStub{}
		req := httptest.NewRequest("POST", "/api/v1/stock-counts/operations/"+op.String()+"/resolve", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "a@test.invalid", "manager"))
		out := httptest.NewRecorder()
		countHTTPRouter(store).ServeHTTP(out, req)
		if out.Code != 400 || store.calls != 0 {
			t.Fatalf("invalid body accepted %d %s", out.Code, body)
		}
	}
	var v any
	if err := json.Unmarshal([]byte(valid), &v); err != nil {
		t.Fatal(err)
	}
}
