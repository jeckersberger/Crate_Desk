package httphandler_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

func (h *expenseHarness) call(method, path, role string, body any) *httptest.ResponseRecorder {
	return h.doRequest(testutil.WithAuth(testutil.NewJSONRequest(method, path, body), h.userID, h.tenantID, "a@t.de", role))
}

func (h *expenseHarness) upload(t *testing.T, role, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/expenses/"+uuid.NewString()+"/receipts", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", role))
}

func TestReceiptUpload(t *testing.T) {
	pdf := []byte("%PDF-1.7\nTestbeleg")
	h := newExpenseHarness()
	var stored *domain.ExpenseReceipt
	h.receiptRepo.createFn = func(_ context.Context, r *domain.ExpenseReceipt) error { stored = r; return nil }

	w := h.upload(t, "manager", `C:\Belege\Rechnung März.pdf`, pdf)
	testutil.AssertStatus(t, w, http.StatusCreated)
	if stored == nil || !bytes.Equal(stored.Content, pdf) || stored.MimeType != "application/pdf" || stored.FileName != "Rechnung März.pdf" || stored.TenantID != h.tenantID {
		t.Fatalf("falsch gespeichert: %+v", stored)
	}
	if strings.Contains(w.Body.String(), "Content\"") || strings.Contains(w.Body.String(), h.tenantID.String()) {
		t.Fatalf("Antwort enthält interne Daten: %s", w.Body)
	}

	for name, test := range map[string]struct {
		role    string
		content []byte
		status  int
	}{
		"HTML als PDF":  {"admin", []byte("<html><script>alert(1)</script>"), http.StatusUnsupportedMediaType},
		"SVG":           {"admin", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), http.StatusUnsupportedMediaType},
		"leer":          {"admin", nil, http.StatusBadRequest},
		"zu groß":       {"admin", append([]byte("%PDF-1.7\n"), make([]byte, 10<<20)...), http.StatusRequestEntityTooLarge},
		"weit zu groß":  {"admin", append([]byte("%PDF-1.7\n"), make([]byte, 12<<20)...), http.StatusRequestEntityTooLarge},
		"falsche Rolle": {"user", pdf, http.StatusForbidden},
	} {
		if got := h.upload(t, test.role, "beleg.pdf", test.content).Code; got != test.status {
			t.Errorf("%s: Status %d, erwartet %d", name, got, test.status)
		}
	}
	large := append([]byte("%PDF-1.7\n"), make([]byte, 9<<20)...)
	testutil.AssertStatus(t, h.upload(t, "admin", "gross.pdf", large), http.StatusCreated)
	testutil.AssertStatus(t, h.call(http.MethodPost, "/api/v1/expenses/"+uuid.NewString()+"/receipts", "admin", map[string]any{"file_path": "/x"}), http.StatusBadRequest)
}

func TestReceiptDownloadIsAttachment(t *testing.T) {
	h := newExpenseHarness()
	h.receiptRepo.content = &domain.ExpenseReceipt{FileName: `Beleg "ä".pdf`, MimeType: "application/pdf", Content: []byte("%PDF-1.7")}
	path := "/api/v1/expenses/" + uuid.NewString() + "/receipts/" + uuid.NewString()
	testutil.AssertStatus(t, h.call(http.MethodGet, path, "user", nil), http.StatusForbidden)
	w := h.call(http.MethodGet, path, "manager", nil)
	testutil.AssertStatus(t, w, http.StatusOK)
	if !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment; filename") || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("Kopfzeilen: %v", w.Header())
	}
	h.receiptRepo.content, h.receiptRepo.contentErr = nil, apperrors.ErrNotFound
	testutil.AssertStatus(t, h.call(http.MethodGet, path, "manager", nil), http.StatusNotFound)
}

func TestExpenseRulesOverHTTP(t *testing.T) {
	h := newExpenseHarness()
	valid := func(change map[string]any) map[string]any {
		body := map[string]any{"description": "Taxi", "amount": 11900, "vat_rate": 1900}
		for key, value := range change {
			body[key] = value
		}
		return body
	}
	w := h.call(http.MethodPost, "/api/v1/expenses", "manager", valid(nil))
	testutil.AssertStatus(t, w, http.StatusCreated)
	testutil.AssertBodyContains(t, w, `"vat_amount":1900,"net_amount":10000`)
	testutil.AssertBodyContains(t, w, `"project_id":null`)

	for name, body := range map[string]map[string]any{
		"negativ":            valid(map[string]any{"amount": -5}),
		"riesig":             valid(map[string]any{"amount": int64(9_000_000_000_000_000)}),
		"Euro statt Cent":    valid(map[string]any{"amount": 12.5}),
		"lange Beschreibung": valid(map[string]any{"description": strings.Repeat("ä", 501)}),
		"langer Lieferant":   valid(map[string]any{"vendor": strings.Repeat("x", 300)}),
		"Datum":              valid(map[string]any{"expense_date": "2026-02-30"}),
		"Steuersatz":         valid(map[string]any{"vat_rate": -1}),
		"Zahltag":            valid(map[string]any{"paid_date": "2099-01-01"}),
		"IBAN":               valid(map[string]any{"vendor_iban": "abc"}),
		"Kategorie":          valid(map[string]any{"category_id": "abc"}),
		"Bewirtung ohne Ort": valid(map[string]any{"expense_type": "entertainment"}),
	} {
		if got := h.call(http.MethodPost, "/api/v1/expenses", "admin", body); got.Code != http.StatusBadRequest {
			t.Errorf("%s: Status %d: %s", name, got.Code, got.Body)
		}
	}
	id := "/api/v1/expenses/" + uuid.NewString()
	for _, request := range [][2]string{{"POST", "/api/v1/expenses"}, {"PUT", id}, {"DELETE", id}, {"PATCH", id + "/approve"}, {"PATCH", id + "/reject"}, {"PATCH", id + "/reopen"}, {"PATCH", id + "/cancel"}, {"PATCH", id + "/paid"}, {"POST", "/api/v1/expense-categories"}, {"POST", "/api/v1/expense-categories/defaults"}} {
		testutil.AssertStatus(t, h.call(request[0], request[1], "user", valid(nil)), http.StatusForbidden)
	}
	h.catRepo.getByIDFn = func(context.Context, uuid.UUID, uuid.UUID) (*domain.ExpenseCategory, error) {
		return nil, apperrors.ErrNotFound
	}
	testutil.AssertStatus(t, h.call(http.MethodPost, "/api/v1/expenses", "admin", valid(map[string]any{"category_id": uuid.NewString()})), http.StatusNotFound)

	h.expRepo.getByIDFn = func(_ context.Context, id, tid uuid.UUID) (*domain.Expense, error) {
		return &domain.Expense{ID: id, TenantID: tid, Status: domain.StatusApproved}, nil
	}
	testutil.AssertStatus(t, h.call(http.MethodPut, id, "admin", valid(nil)), http.StatusConflict)
	testutil.AssertStatus(t, h.call(http.MethodDelete, id, "admin", nil), http.StatusConflict)
	testutil.AssertStatus(t, h.call(http.MethodPatch, id+"/reject", "admin", map[string]string{"reason": "x"}), http.StatusConflict)
	testutil.AssertStatus(t, h.call(http.MethodPatch, id+"/reopen", "admin", nil), http.StatusConflict)
	testutil.AssertStatus(t, h.call(http.MethodPatch, id+"/paid", "admin", map[string]string{"paid_date": "2099-01-01"}), http.StatusBadRequest)
	w = h.call(http.MethodPatch, id+"/paid", "admin", map[string]string{"paid_date": "2026-01-02"})
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, `"paid_date":"2026-01-02"`)
	testutil.AssertStatus(t, h.call(http.MethodGet, "/api/v1/expenses/tax-year?year=abc", "manager", nil), http.StatusBadRequest)
	testutil.AssertStatus(t, h.call(http.MethodGet, "/api/v1/expenses/tax-year?year=2026", "user", nil), http.StatusForbidden)
	testutil.AssertStatus(t, h.call(http.MethodGet, "/api/v1/expenses/tax-year?year=2026", "manager", nil), http.StatusOK)
	testutil.AssertStatus(t, h.call(http.MethodPatch, id+"/cancel", "admin", map[string]string{"reason": " "}), http.StatusBadRequest)
	testutil.AssertStatus(t, h.call(http.MethodPatch, id+"/cancel", "admin", map[string]string{"reason": "Falscher Betrag"}), http.StatusOK)
}
