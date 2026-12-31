package httphandler_test

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAvailabilityStrictDatesQuantityAndJSON(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Strict check")
	base := `{"equipment_id":"` + id.String() + `","start_date":"2028-02-29","end_date":"2028-02-29","quantity":1}`
	invalid := []string{strings.Replace(base, `"quantity":1`, `"quantity":0`, 1), strings.Replace(base, `"quantity":1`, `"quantity":null`, 1), strings.Replace(base, `"quantity":1`, `"quantity":1.5`, 1), strings.Replace(base, `"quantity":1`, `"quantity":2147483648`, 1), strings.Replace(base, `"quantity":1`, `"quantity":1,"quantity":2`, 1), strings.Replace(base, `"quantity":1`, `"quantity":1,"project_id":"`+uuid.NewString()+`"`, 1), strings.Replace(base, `2028-02-29`, `2027-02-29`, 1), strings.Replace(base, `"end_date":"2028-02-29"`, `"end_date":"2028-02-28"`, 1), strings.Replace(base, `"end_date":"2028-02-29"`, `"end_date":"2030-03-01"`, 1), strings.Replace(base, id.String(), uuid.Nil.String(), 1), base + `{}`, "null", strings.Repeat(" ", 65537) + base}
	for _, body := range invalid {
		req := httptest.NewRequest("POST", "/api/v1/equipment/availability-check", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+h.viewerToken())
		w := h.do(req)
		if w.Code != 400 {
			t.Fatalf("invalid read accepted %d: %.160s", w.Code, body)
		}
	}
	req := httptest.NewRequest("POST", "/api/v1/equipment/availability-check", strings.NewReader(base))
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "2028-02-29T23:00:00Z")
	for _, query := range []string{"from=2028-02-29&to=2028-02-29&from=2028-03-01", "from=2028-02-29&to=2028-02-29&unknown=1", "from=2028-02-29&to=2028-02-29&category_id=" + uuid.Nil.String()} {
		req := httptest.NewRequest("GET", "/api/v1/equipment/availability?"+query, nil)
		req.Header.Set("Authorization", "Bearer "+h.viewerToken())
		testutil.AssertStatus(t, h.do(req), 400)
	}
}
func TestAvailabilityBatchBoundsDuplicatesAndReadRoles(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	h.seedEquipment(id, "Batch checked")
	item := map[string]any{"equipment_id": id, "start_date": "2028-01-01", "end_date": "2028-01-02", "quantity": 1}
	for _, items := range [][]map[string]any{{}, {item, item}, make([]map[string]any, 101)} {
		req := testutil.NewJSONRequest("POST", "/api/v1/equipment/batch-availability", map[string]any{"items": items})
		req.Header.Set("Authorization", "Bearer "+h.viewerToken())
		testutil.AssertStatus(t, h.do(req), 400)
	}
	for _, role := range []string{"viewer", "user", "manager", "admin"} {
		req := testutil.NewJSONRequest("POST", "/api/v1/equipment/batch-availability", map[string]any{"items": []any{item}})
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(h.adminID, h.tenantID, "reader@test.invalid", role))
		testutil.AssertStatus(t, h.do(req), 200)
	}
	raw, _ := json.Marshal(item)
	body := `{"items":[` + strings.Replace(string(raw), `"quantity":1`, `"quantity":1,"quantity":2`, 1) + `]}`
	req := httptest.NewRequest("POST", "/api/v1/equipment/batch-availability", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.viewerToken())
	testutil.AssertStatus(t, h.do(req), 400)
	// JWT tenant is authoritative; a forged tenant header cannot reveal a row.
	req = testutil.NewJSONRequest("POST", "/api/v1/equipment/availability-check", item)
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(h.adminID, uuid.New(), "foreign@test.invalid", "viewer"))
	req.Header.Set("X-Tenant-ID", h.tenantID.String())
	testutil.AssertStatus(t, h.do(req), 404)
}
