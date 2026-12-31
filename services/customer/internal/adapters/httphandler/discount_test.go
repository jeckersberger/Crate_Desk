package httphandler_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func TestCustomer_DocumentLanguage(t *testing.T) {
	h := newTestHarness()
	path := "/api/v1/customers/" + h.seedCustomer("Kunde").ID.String()
	for _, tc := range []struct {
		body, language string
		status         int
	}{
		{`{"document_language":"en"}`, "en", 200}, {`{"notes":"x"}`, "en", 200}, {`{"document_language":""}`, "", 200},
		{`{"document_language":"<b>"}`, "", 400}, {`{"document_language":"english"}`, "", 400},
	} {
		request := httptest.NewRequest("PUT", path, strings.NewReader(tc.body))
		request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(h.userID, h.tenantID, "a@test.de", "user"))
		answer := h.do(request)
		var result struct {
			Data struct {
				Language string `json:"document_language"`
			}
		}
		_ = json.Unmarshal(answer.Body.Bytes(), &result)
		if answer.Code != tc.status || result.Data.Language != tc.language {
			t.Errorf("%s: %d, Sprache %q", tc.body, answer.Code, result.Data.Language)
		}
	}
}

func TestCustomer_Discount(t *testing.T) {
	h := newTestHarness()
	customer := h.seedCustomer("Stammkunde")
	customer.DiscountBP = 500
	call := func(role, method, path, body string) (int, int64) {
		t.Helper()
		request := httptest.NewRequest(method, "/api/v1/customers"+path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(h.userID, h.tenantID, "a@test.de", role))
		answer := h.do(request)
		var result struct {
			Data struct {
				DiscountBP int64 `json:"discount_bp"`
			}
		}
		_ = json.Unmarshal(answer.Body.Bytes(), &result)
		return answer.Code, result.Data.DiscountBP
	}
	path := "/" + customer.ID.String()
	for _, tc := range []struct {
		name, role, method, path, body string
		status                         int
		discount                       int64
	}{
		{"unveränderter Rabatt im Formular", "user", "PUT", path, `{"company_name":"Neu","discount_bp":500}`, 200, 500},
		{"Mitarbeiter ändert Rabatt", "user", "PUT", path, `{"discount_bp":600}`, 403, 0},
		{"Mitarbeiter legt mit Rabatt an", "user", "POST", "/", `{"company_name":"X","discount_bp":100}`, 403, 0},
		{"Mitarbeiter legt ohne Rabatt an", "user", "POST", "/", `{"company_name":"X","discount_bp":0}`, 201, 0},
		{"Leitung ändert Rabatt", "manager", "PUT", path, `{"discount_bp":1250}`, 200, 1250},
		{"Rabatt bleibt ohne Angabe", "admin", "PUT", path, `{"notes":"x"}`, 200, 1250},
		{"Rabatt entfernen", "admin", "PUT", path, `{"discount_bp":0}`, 200, 0},
		{"über 100 Prozent", "admin", "PUT", path, `{"discount_bp":10001}`, 400, 0},
		{"negativ", "admin", "POST", "/", `{"company_name":"X","discount_bp":-1}`, 400, 0},
		{"Kommazahl", "admin", "PUT", path, `{"discount_bp":1.5}`, 400, 0},
	} {
		if status, discount := call(tc.role, tc.method, tc.path, tc.body); status != tc.status || discount != tc.discount {
			t.Errorf("%s: %d, Rabatt %d", tc.name, status, discount)
		}
	}
}
