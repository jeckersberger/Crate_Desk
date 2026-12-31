package httphandler_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func data(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return envelope.Data
}

func TestInvoice_InputLimits(t *testing.T) {
	h := newTestHarness()
	item := func(quantity, price any) map[string]any {
		return map[string]any{"customer_name": "Kunde", "items": []map[string]any{{"description": "x", "quantity": quantity, "unit_price": price}}}
	}
	for name, body := range map[string]map[string]any{
		"langer Name":       {"customer_name": strings.Repeat("ä", 201)},
		"negativer Preis":   item(1, -1),
		"negative Menge":    item(-1, 1),
		"riesiger Preis":    item(1, int64(9_000_000_000_000_000_000)),
		"Überlauf":          item(1, json.Number("99999999999999999999999")),
		"Preis mit Komma":   item(1, 1.5),
		"Menge zu genau":    item(1.2345, 100),
		"Menge null":        item(0, 100),
		"ungültige E-Mail":  {"customer_name": "Kunde", "customer_email": "keine"},
		"ungültiges Datum":  {"customer_name": "Kunde", "invoice_date": "2026-02-31"},
		"Fälligkeit zuvor":  {"customer_name": "Kunde", "invoice_date": "2026-02-10", "due_date": "2026-02-01"},
		"unbekannter Typ":   {"customer_name": "Kunde", "invoice_type": "geschenk"},
		"Rabatt über 100 %": {"customer_name": "Kunde", "discount_pct": 10001},
	} {
		if w := h.as("POST", "/api/v1/invoices", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: Status %d statt 400: %s", name, w.Code, w.Body)
		}
	}
	if w := h.as("POST", "/api/v1/invoices", item(2.5, 6550)); w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"total_net":16375`) {
		t.Errorf("2,5 Stunden müssen erlaubt sein: %s", w.Body)
	}
	if w := h.as("POST", "/api/v1/invoices", map[string]any{"customer_name": strings.Repeat("ä", 200)}); w.Code != http.StatusCreated {
		t.Errorf("200 Zeichen müssen erlaubt sein: %s", w.Body)
	}
}

func TestInvoice_SendAndPDF(t *testing.T) {
	h := newTestHarness()
	draft := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(draft.ID)
	path := "/api/v1/invoices/" + draft.ID.String()
	testutil.AssertStatus(t, h.as("POST", path+"/send", nil), http.StatusConflict)
	testutil.AssertStatus(t, h.as("POST", path+"/finalize", nil), http.StatusOK)

	h.mailer.err = errors.New("smtp down")
	if w := h.as("POST", path+"/send", nil); w.Code < 500 {
		t.Fatalf("Versandfehler muss gemeldet werden, Status %d", w.Code)
	}
	if status := h.store.invoices[draft.ID].Status; status != domain.StatusFinalized {
		t.Fatalf("Status nach Fehlversand: %s", status)
	}
	h.mailer.err = nil
	testutil.AssertStatus(t, h.as("POST", path+"/send", nil), http.StatusOK)
	if h.store.invoices[draft.ID].Status != domain.StatusSent || len(h.mailer.sent) != 1 {
		t.Fatal("Rechnung nicht als versendet gespeichert")
	}
	mail := h.mailer.sent[0]
	if mail.To != "kunde@test.de" || !strings.HasPrefix(string(mail.Attachments[0].Data), "%PDF") {
		t.Fatalf("falsche E-Mail: %s", mail.To)
	}
	w := h.as("GET", path+"/pdf", nil)
	testutil.AssertStatus(t, w, http.StatusOK)
	if !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || !strings.HasPrefix(w.Body.String(), "%PDF") {
		t.Fatal("kein PDF erhalten")
	}
}

func TestInvoice_FinalizeNeedsCompanyData(t *testing.T) {
	h := newTestHarness()
	draft := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(draft.ID)
	h.company.issuer.TaxNumber, h.company.issuer.VatID = "", ""
	w := h.as("POST", "/api/v1/invoices/"+draft.ID.String()+"/finalize", nil)
	testutil.AssertStatus(t, w, http.StatusBadRequest)
	testutil.AssertBodyContains(t, w, "Steuernummer")
	if h.store.invoices[draft.ID].InvoiceNumber != "" {
		t.Fatal("Nummer trotz Fehler vergeben")
	}
}

func TestViewerCannotWrite(t *testing.T) {
	h := newTestHarness()
	id := uuid.NewString()
	for _, route := range [][2]string{
		{"POST", "/api/v1/quotes"}, {"PUT", "/api/v1/quotes/" + id}, {"DELETE", "/api/v1/quotes/" + id}, {"POST", "/api/v1/quotes/" + id + "/share"},
		{"DELETE", "/api/v1/quotes/" + id + "/share"}, {"POST", "/api/v1/quotes/" + id + "/send"}, {"PATCH", "/api/v1/quotes/" + id + "/status"},
		{"POST", "/api/v1/quotes/" + id + "/convert-to-invoice"}, {"POST", "/api/v1/dunning/check"}, {"POST", "/api/v1/dunning/send-reminder"},
		{"PUT", "/api/v1/dunning/config"}, {"POST", "/api/v1/dunning/entries/" + id + "/send"}, {"POST", "/api/v1/dunning/entries/" + id + "/cancel"},
		{"POST", "/api/v1/banking/import"}, {"POST", "/api/v1/banking/auto-match"}, {"POST", "/api/v1/banking/confirm-match"},
		{"POST", "/api/v1/invoices/" + id + "/mark-sent"}, {"POST", "/api/v1/invoices/" + id + "/reversal"},
	} {
		req := testutil.NewJSONRequest(route[0], route[1], map[string]any{})
		req.Header.Set("Authorization", "Bearer "+h.viewerToken())
		if w := h.do(req); w.Code != http.StatusForbidden {
			t.Errorf("%s %s: Status %d statt 403", route[0], route[1], w.Code)
		}
	}
}

// TestQuoteCustomerFlow geht den ganzen Weg: Entwurf, Link, Ansicht, Annahme, Rechnung.
func TestQuoteCustomerFlow(t *testing.T) {
	h := newTestHarness()
	created := h.as("POST", "/api/v1/quotes", map[string]any{"customer_name": "Kundin", "customer_email": "kundin@example.com", "notes": "GEHEIM intern",
		"items": []map[string]any{{"description": "Bühne", "quantity": 2, "unit_price": 10000}}})
	testutil.AssertStatus(t, created, http.StatusCreated)
	quote := data(t, created.Body.Bytes())
	path := "/api/v1/quotes/" + quote["id"].(string)

	shared := h.as("POST", path+"/share", nil)
	testutil.AssertStatus(t, shared, http.StatusOK)
	public := "/api/v1/public/quotes/" + data(t, shared.Body.Bytes())["token"].(string)

	view := h.do(testutil.NewJSONRequest("GET", public, nil))
	testutil.AssertStatus(t, view, http.StatusOK)
	testutil.AssertBodyContains(t, view, `"can_respond":true`)
	testutil.AssertBodyContains(t, view, `"total_gross":23800`)
	for _, secret := range []string{"GEHEIM", "tenant_id", "public_token", quote["id"].(string), h.tenantID.String(), "customer_email", "tax_number", "iban"} {
		testutil.AssertBodyNotContains(t, view, secret)
	}
	if view.Header().Get("Cache-Control") != "no-store" {
		t.Error("öffentliche Ansicht darf nicht zwischengespeichert werden")
	}
	testutil.AssertStatus(t, h.do(testutil.NewJSONRequest("GET", public+"/pdf", nil)), http.StatusOK)

	answer := map[string]any{"response": "accepted", "message": "Passt"}
	testutil.AssertStatus(t, h.do(testutil.NewJSONRequest("POST", public+"/respond", answer)), http.StatusOK)
	answer["response"] = "declined"
	testutil.AssertStatus(t, h.do(testutil.NewJSONRequest("POST", public+"/respond", answer)), http.StatusConflict)

	testutil.AssertStatus(t, h.as("DELETE", path+"/share", nil), http.StatusNoContent)
	testutil.AssertStatus(t, h.do(testutil.NewJSONRequest("GET", public, nil)), http.StatusNotFound)
	testutil.AssertStatus(t, h.as("POST", path+"/convert-to-invoice", nil), http.StatusCreated)
	testutil.AssertStatus(t, h.as("POST", path+"/convert-to-invoice", nil), http.StatusConflict)
}

func TestQuote_ExpiredCannotBeAccepted(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusSent)
	h.seedQuoteItem(q.ID)
	q.PublicToken, q.ValidUntil = token("expired"), day(-1)
	h.store.quotes[q.ID] = *q
	view := h.do(testutil.NewJSONRequest("GET", "/api/v1/public/quotes/"+q.PublicToken, nil))
	testutil.AssertBodyContains(t, view, `"status":"expired"`)
	testutil.AssertBodyContains(t, view, `"can_respond":false`)
	w := h.do(testutil.NewJSONRequest("POST", "/api/v1/public/quotes/"+q.PublicToken+"/respond", map[string]any{"response": "accepted"}))
	testutil.AssertStatus(t, w, http.StatusConflict)
}

func TestQuote_SendMailContainsLink(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusDraft)
	h.seedQuoteItem(q.ID)
	testutil.AssertStatus(t, h.as("POST", "/api/v1/quotes/"+q.ID.String()+"/send", nil), http.StatusOK)
	stored := h.store.quotes[q.ID]
	if stored.Status != domain.QuoteStatusSent || !strings.Contains(h.mailer.sent[0].HTML, "https://app.example/portal/quote/"+stored.PublicToken) {
		t.Fatalf("E-Mail ohne Kundenlink: %s", stored.Status)
	}
}

func TestPortal_LimitsGuessing(t *testing.T) {
	h := newTestHarness()
	q := h.seedQuote(domain.QuoteStatusSent)
	q.PublicToken = token("limit")
	h.store.quotes[q.ID] = *q
	call := func(value, client string) int {
		req := testutil.NewJSONRequest("GET", "/api/v1/public/quotes/"+value, nil)
		req.RemoteAddr = "10.0.0.2:1234" // Gateway
		req.Header.Set("X-Forwarded-For", "198.51.100.7, "+client)
		return h.do(req).Code
	}
	for i := 0; i < 30; i++ {
		if code := call(token("wrong"), "203.0.113.5"); code != http.StatusNotFound {
			t.Fatalf("Versuch %d: Status %d", i, code)
		}
	}
	if code := call(q.PublicToken, "203.0.113.5"); code != http.StatusTooManyRequests {
		t.Fatalf("Status %d statt 429", code)
	}
	if code := call(q.PublicToken, "203.0.113.6"); code != http.StatusOK {
		t.Fatalf("andere Kunden dürfen nicht gesperrt sein: %d", code)
	}
}

func TestDunning_FailedMailLeavesNoEntry(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusSent)
	h.seedInvoiceItem(inv.ID)
	body := map[string]any{"invoice_id": inv.ID.String(), "delivery": "email"}
	h.mailer.err = errors.New("smtp down")
	if w := h.as("POST", "/api/v1/dunning/send-reminder", body); w.Code < 500 {
		t.Fatalf("Status %d", w.Code)
	}
	if len(h.store.dunning) != 0 || h.store.invoices[inv.ID].Status != domain.StatusSent {
		t.Fatal("Mahnung trotz Fehlversand gespeichert")
	}
	h.mailer.err = nil
	testutil.AssertStatus(t, h.as("POST", "/api/v1/dunning/send-reminder", body), http.StatusCreated)
	if len(h.mailer.sent[0].Attachments) != 2 {
		t.Fatal("Mahnschreiben und Rechnung müssen anhängen")
	}
	body["level"] = "reminder"
	testutil.AssertStatus(t, h.as("POST", "/api/v1/dunning/send-reminder", body), http.StatusConflict)
}

func TestDunning_NotOverdue(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusSent)
	inv.DueDate = day(0)
	h.store.invoices[inv.ID] = *inv
	testutil.AssertStatus(t, h.as("POST", "/api/v1/dunning/send-reminder", map[string]any{"invoice_id": inv.ID.String()}), http.StatusConflict)
}

func TestBodyLimitOnlyForBankImport(t *testing.T) {
	h := newTestHarness()
	big := strings.Repeat("a", 2<<20)
	testutil.AssertStatus(t, h.as("POST", "/api/v1/invoices", map[string]any{"customer_name": big}), http.StatusRequestEntityTooLarge)
	if w := h.as("POST", "/api/v1/banking/import", big); w.Code == http.StatusRequestEntityTooLarge {
		t.Fatal("Bankimport muss 2 MB annehmen")
	}
	testutil.AssertStatus(t, h.as("POST", "/api/v1/banking/import", strings.Repeat("a", 11<<20)), http.StatusRequestEntityTooLarge)
}
