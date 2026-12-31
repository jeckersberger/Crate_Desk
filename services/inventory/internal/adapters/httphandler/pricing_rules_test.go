package httphandler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func (h *testHarness) price(t *testing.T, role, method, path, body string, result any) int {
	t.Helper()
	request := httptest.NewRequest(method, "/api/v1/price-rules"+path, strings.NewReader(body))
	if role != "" {
		request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(h.adminID, h.tenantID, "a@test.de", role))
	}
	answer := h.do(request)
	if answer.Code == http.StatusInternalServerError {
		t.Errorf("%s %s: %s", method, path, answer.Body)
	}
	if result != nil {
		if err := json.Unmarshal(answer.Body.Bytes(), &struct{ Data any }{result}); err != nil {
			t.Fatalf("%s: %v", answer.Body, err)
		}
	}
	return answer.Code
}

func TestPricingRoles(t *testing.T) {
	h := newTestHarness()
	rule := uuid.New()
	h.seedPriceRule(rule, 100)
	body := `{"equipment_id":"` + uuid.NewString() + `","base_price_day":1}`
	for _, tc := range []struct {
		method, path, body string
		viewer             int
	}{
		{"GET", "/", "", 200},
		{"GET", "/factors", "", 200},
		{"POST", "/preview", `{"day_price":100,"quantity":1,"start_date":"2026-01-01","end_date":"2026-01-01"}`, 200},
		{"POST", "/calculate", `{"lines":[{"equipment_id":"` + uuid.NewString() + `","quantity":1,"start_date":"2026-01-01","end_date":"2026-01-01"}]}`, 200},
		{"POST", "/", body, 403},
		{"PUT", "/factors", `{"factors":[]}`, 403},
		{"GET", "/settings", "", 200},
		{"PUT", "/settings", `{"billing_day":"hours24"}`, 403},
		{"PUT", "/" + rule.String(), `{"base_price_day":5}`, 403},
		{"DELETE", "/" + rule.String(), "", 403},
	} {
		if code := h.price(t, "", tc.method, tc.path, tc.body, nil); code != 401 {
			t.Errorf("%s %s ohne Anmeldung: %d", tc.method, tc.path, code)
		}
		for _, role := range []string{"viewer", "user"} {
			if code := h.price(t, role, tc.method, tc.path, tc.body, nil); code != tc.viewer {
				t.Errorf("%s %s als %s: %d", tc.method, tc.path, role, code)
			}
		}
		if code := h.price(t, "manager", tc.method, tc.path, tc.body, nil); code >= 300 {
			t.Errorf("%s %s als Leitung: %d", tc.method, tc.path, code)
		}
	}
	if code := h.price(t, "admin", "DELETE", "/"+rule.String(), "", nil); code != 404 {
		t.Errorf("schon gelöscht: %d", code)
	}
}

func TestPricingRejectsBadInput(t *testing.T) {
	h := newTestHarness()
	target := `"equipment_id":"` + uuid.NewString() + `"`
	for name, tc := range map[string][3]string{
		"ohne Zuordnung":      {"POST", "/", `{"base_price_day":5000}`},
		"Kommazahl":           {"POST", "/", `{` + target + `,"base_price_day":50.5}`},
		"altes Feld":          {"POST", "/", `{` + target + `,"tier2_from_days":3}`},
		"zwei Dokumente":      {"POST", "/", `{` + target + `}{}`},
		"kaputte Saison":      {"POST", "/", `{` + target + `,"season_start":"31.02.","season_end":"2026-01-01","season_adjust_bp":1}`},
		"Faktoren fehlen":     {"PUT", "/factors", `{}`},
		"doppelter Faktor":    {"PUT", "/factors", `{"factors":[{"from_days":1,"value":1},{"from_days":1,"value":2}]}`},
		"Filter ohne ID":      {"GET", "/?equipment_id=x", ""},
		"keine Positionen":    {"POST", "/calculate", `{"lines":[]}`},
		"Vorschau ohne Datum": {"POST", "/preview", `{"day_price":1,"quantity":1}`},
	} {
		if code := h.price(t, "admin", tc[0], tc[1], tc[2], nil); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
}

func TestPricingRuleRoundTrip(t *testing.T) {
	h := newTestHarness()
	device := uuid.New()
	h.seedEquipment(device, "Box") // 50 Euro je Tag, 250 Euro je Woche
	var factors struct{ Factors []map[string]any }
	if code := h.price(t, "admin", "PUT", "/factors", `{"factors":[{"from_days":3,"value":20000},{"from_days":1,"value":10000}]}`, &factors); code != 200 || len(factors.Factors) != 2 || factors.Factors[0]["from_days"] != 1.0 || factors.Factors[0]["kind"] != "factor" {
		t.Fatalf("%d %+v", code, factors)
	}
	var priced struct {
		Discount int64 `json:"customer_discount_bp"`
		Lines    []struct {
			Priced bool
			Price  struct {
				UnitPrice   int64  `json:"unit_price"`
				TotalNet    int64  `json:"total_net"`
				AppliedRule string `json:"applied_rule"`
				Explanation []string
			}
		}
	}
	calculate := func(applied string, unit int64) {
		t.Helper()
		code := h.price(t, "user", "POST", "/calculate", `{"customer_id":"`+uuid.NewString()+`","lines":[{"equipment_id":"`+device.String()+`","quantity":2,"start_date":"2026-05-01","end_date":"2026-05-04"}]}`, &priced)
		if code != 200 || priced.Discount != 1000 || priced.Lines[0].Price.AppliedRule != applied || priced.Lines[0].Price.UnitPrice != unit || priced.Lines[0].Price.TotalNet != unit*2*9/10 || len(priced.Lines[0].Price.Explanation) < 3 {
			t.Errorf("%d %+v", code, priced)
		}
	}
	calculate("company_factors", 10000)
	var rule struct {
		ID    string
		Tiers []any
	}
	if code := h.price(t, "admin", "POST", "/", `{"equipment_id":"`+device.String()+`","tiers":[{"from_days":4,"kind":"total","value":7700}]}`, &rule); code != 201 {
		t.Fatal(code)
	}
	calculate("equipment_rule", 7700)
	if code := h.price(t, "admin", "PUT", "/"+rule.ID, `{"tiers":[]}`, &rule); code != 200 || rule.Tiers == nil || len(rule.Tiers) != 0 {
		t.Errorf("Staffeln leeren: %d %+v", code, rule)
	}
	calculate("equipment_rule", 20000)
	if code := h.price(t, "admin", "DELETE", "/"+rule.ID, "", nil); code != 204 {
		t.Errorf("löschen: %d", code)
	}
	calculate("company_factors", 10000)
}

// Genau diese Angaben schickt die Seite „Preise“, auch die leeren.
func TestPricingAcceptsPageInput(t *testing.T) {
	h := newTestHarness()
	device := uuid.New()
	h.seedEquipment(device, "Box")
	rule := func(target string) string {
		return `{` + target + `,"base_price_day":10000,"base_price_week":null,"use_company_factors":false,"is_active":true,
			"tiers":[{"from_days":3,"kind":"total","value":25000,"extra_per_day":5000},{"from_days":14,"kind":"day_price","value":4500,"extra_per_day":0}],
			"quantity_tiers":[{"from_quantity":10,"discount_bp":750}],"season_start":"2026-12-15","season_end":"2027-01-06","season_adjust_bp":-2000}`
	}
	var price struct {
		TotalNet int64 `json:"total_net"`
	}
	preview := `{"rule":` + rule(`"equipment_id":null,"category_id":null`) + `,"day_price":10000,"week_price":0,"quantity":1,"start_date":"2026-05-01","end_date":"2026-05-04"}`
	if code := h.price(t, "manager", "POST", "/preview", preview, &price); code != 200 || price.TotalNet != 30000 {
		t.Fatalf("Vorschau: %d %+v", code, price)
	}
	var saved struct{ ID uuid.UUID }
	body := rule(`"equipment_id":"` + device.String() + `","category_id":null`)
	if code := h.price(t, "manager", "POST", "/", body, &saved); code != 201 {
		t.Fatalf("Anlegen: %d", code)
	}
	cleared := `{"equipment_id":"` + device.String() + `","category_id":null,"base_price_day":0,"base_price_week":null,"use_company_factors":true,"tiers":[],"quantity_tiers":[],"season_start":null,"season_end":null,"season_adjust_bp":0,"is_active":true}`
	if code := h.price(t, "manager", "PUT", "/"+saved.ID.String(), cleared, nil); code != 200 {
		t.Fatalf("Ändern: %d", code)
	}
}
