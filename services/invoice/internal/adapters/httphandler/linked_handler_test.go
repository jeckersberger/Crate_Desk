package httphandler_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// call sendet eine Anfrage und liest den Datenteil der Antwort.
func (h *testHarness) call(t *testing.T, method, path, token string, body any, status int) string {
	t.Helper()
	req := testutil.NewJSONRequest(method, path, body)
	req.Header.Set("Authorization", "Bearer "+token)
	w := h.do(req)
	testutil.AssertStatus(t, w, status)
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if status >= 400 {
		return w.Body.String()
	}
	return string(envelope.Data)
}

func decode[T any](t *testing.T, raw string) (value T) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return value
}

func TestFinalInvoiceThroughTheAPI(t *testing.T) {
	h := newTestHarness()
	base := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(base.ID)
	path, token := "/api/v1/invoices/"+base.ID.String(), h.managerToken()
	h.call(t, "POST", path+"/final", token, nil, 409) // noch kein Abschlag
	partial := decode[domain.Invoice](t, h.call(t, "POST", path+"/partial", token, map[string]any{"percentage": 30}, 201))
	h.call(t, "POST", path+"/final", token, nil, 409) // Teilrechnung noch Entwurf
	h.call(t, "POST", "/api/v1/invoices/"+partial.ID.String()+"/finalize", token, nil, 200)

	advances := decode[[]domain.Advance](t, h.call(t, "GET", path+"/advances", token, nil, 200))
	if len(advances) != 1 || !advances[0].Own || advances[0].Open != 3570 {
		t.Fatalf("Abschläge: %+v", advances)
	}
	for _, denied := range []string{h.viewerToken()} {
		h.call(t, "POST", path+"/final", denied, nil, 403)
		h.call(t, "GET", path+"/advances", denied, nil, 403)
		h.call(t, "GET", path+"/related", denied, nil, 403)
	}
	final := decode[domain.Invoice](t, h.call(t, "POST", path+"/final", token, nil, 201))
	again := decode[domain.Invoice](t, h.call(t, "POST", path+"/final", token, nil, 201))
	if final.ID != again.ID || final.TotalNet != 7000 || final.TotalVat != 1330 || len(final.Deductions) != 1 {
		t.Fatalf("Schlussrechnung %+v, erneut %s", final, again.ID)
	}
	h.call(t, "POST", path+"/finalize", token, nil, 409)
	h.call(t, "POST", "/api/v1/invoices/"+final.ID.String()+"/finalize", token, nil, 200)
	if related := decode[[]domain.Invoice](t, h.call(t, "GET", path+"/related", token, nil, 200)); len(related) != 2 {
		t.Fatalf("%d verknüpfte Belege", len(related))
	}
	h.call(t, "POST", "/api/v1/invoices/"+uuid.NewString()+"/final", token, nil, 404)
}

func TestSeparateServiceMustBeConfirmed(t *testing.T) {
	h := newTestHarness()
	token, project := h.adminToken(), uuid.New()
	create := func(kind string) string {
		body := map[string]any{"invoice_type": kind, "customer_name": "Kunde", "customer_address": "Weg 1\n12345 Ort", "project_id": project, "invoice_date": "2026-04-10", "due_date": "2026-05-10",
			"items": []map[string]any{{"description": "Leistung", "quantity": 1, "unit_price": 5000, "vat_rate": 1900}}}
		return "/api/v1/invoices/" + decode[domain.Invoice](t, h.call(t, "POST", "/api/v1/invoices", token, body, 201)).ID.String()
	}
	h.call(t, "POST", create("advance")+"/finalize", token, nil, 200)
	other := create("invoice")
	h.call(t, "POST", other+"/finalize", token, nil, 409)
	h.call(t, "POST", other+"/finalize", token, map[string]any{"separate_service": true}, 200)
}

func TestCreditNoteThroughTheAPI(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusFinalized)
	h.seedInvoiceItem(inv.ID)
	path, token := "/api/v1/invoices/"+inv.ID.String()+"/credit-note", h.managerToken()
	h.call(t, "POST", path, h.viewerToken(), nil, 403)
	credit := decode[domain.Invoice](t, h.call(t, "POST", path, token, nil, 201))
	if again := decode[domain.Invoice](t, h.call(t, "POST", path, token, nil, 201)); again.ID != credit.ID || credit.TotalGross != inv.TotalGross {
		t.Fatalf("Gutschrift %+v, erneut %s", credit, again.ID)
	}
	tooMuch := map[string]any{"items": []map[string]any{{"description": "Zu viel", "quantity": 1, "unit_price": 10001, "vat_rate": 1900}}}
	h.call(t, "PUT", "/api/v1/invoices/"+credit.ID.String(), token, tooMuch, 409)
	h.call(t, "POST", "/api/v1/invoices", token, map[string]any{"invoice_type": "credit_note", "customer_name": "Kunde"}, 400)
}
