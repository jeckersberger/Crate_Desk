package httphandler_test

import (
	"encoding/json"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"testing"
)

func TestEquipmentSelectionPaginationEmptyWireContract(t *testing.T) {
	for _, path := range []string{"/api/v1/equipment?page=2&per_page=1000", "/api/v1/equipment/search?q=missing&page=2&per_page=1000"} {
		h := newTestHarness()
		req := testutil.NewJSONRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		out := h.do(req)
		testutil.AssertStatus(t, out, 200)
		var envelope struct {
			Data []json.RawMessage `json:"data"`
			Meta struct {
				Page    int `json:"page"`
				PerPage int `json:"per_page"`
				Total   int `json:"total"`
			} `json:"meta"`
		}
		if err := json.Unmarshal(out.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Data == nil || len(envelope.Data) != 0 || envelope.Meta.Page != 2 || envelope.Meta.PerPage != 100 || envelope.Meta.Total != 0 {
			t.Fatal("catalog pagination/empty wire changed", out.Body.String())
		}
	}
}
