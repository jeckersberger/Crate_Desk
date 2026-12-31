package httphandler_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type layoutAnswer struct {
	Data struct {
		Revision int64          `json:"revision"`
		Settings map[string]any `json:"settings"`
		Defaults map[string]any `json:"defaults"`
		Rules    struct {
			Documents []map[string]any `json:"documents"`
			Blocks    []struct{ Key, Reason string }
		} `json:"rules"`
	} `json:"data"`
}

func decodeInto(t *testing.T, w *httptest.ResponseRecorder, status int, target any) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("Status %d statt %d: %s", w.Code, status, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), target); err != nil {
		t.Fatal(err)
	}
}

func (h *testHarness) layout(t *testing.T) layoutAnswer {
	t.Helper()
	var answer layoutAnswer
	decodeInto(t, h.as("GET", "/api/v1/invoices/layouts", nil), http.StatusOK, &answer)
	return answer
}

func logo(t *testing.T, shade uint8) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for x := range 40 {
		picture.SetNRGBA(x, 10, color.NRGBA{shade, 0, 0, 255})
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestLayoutsAreSavedWithRevision(t *testing.T) {
	h := newHarness(true)
	first := h.layout(t)
	if first.Data.Revision != 0 || len(first.Data.Rules.Documents) != len(domain.LayoutTypes) || len(first.Data.Rules.Blocks) == 0 || first.Data.Rules.Blocks[0].Reason == "" {
		t.Fatalf("Vorgaben: %+v", first.Data.Rules)
	}
	style := first.Data.Settings["style"].(map[string]any)
	style["accent_color"] = "#112233"
	body := map[string]any{"revision": 0, "settings": first.Data.Settings}
	var saved layoutAnswer
	decodeInto(t, h.as("PUT", "/api/v1/invoices/layouts", body), http.StatusOK, &saved)
	if saved.Data.Revision != 1 || saved.Data.Settings["style"].(map[string]any)["accent_color"] != "#112233" || saved.Data.Defaults["style"].(map[string]any)["accent_color"] == "#112233" {
		t.Fatalf("gespeichert: %+v", saved.Data)
	}
	if w := h.as("PUT", "/api/v1/invoices/layouts", body); w.Code != http.StatusConflict {
		t.Fatalf("veralteter Stand angenommen: %d", w.Code)
	}
	delete(style["blocks"].(map[string]any), "tax")
	if w := h.as("PUT", "/api/v1/invoices/layouts", map[string]any{"revision": 1, "settings": first.Data.Settings}); w.Code != http.StatusBadRequest || !bytes.Contains(w.Body.Bytes(), []byte("nicht entfernt")) {
		t.Fatalf("Pflichtblock entfernt: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"PUT /api/v1/invoices/layouts", "GET /api/v1/invoices/layouts", "POST /api/v1/invoices/layouts/preview", "POST /api/v1/invoices/documents"} {
		var method, target string
		method, target = path[:bytes.IndexByte([]byte(path), ' ')], path[bytes.IndexByte([]byte(path), ' ')+1:]
		req := testutil.NewJSONRequest(method, target, body)
		req.Header.Set("Authorization", "Bearer "+h.viewerToken())
		if w := h.do(req); w.Code != http.StatusForbidden {
			t.Errorf("%s ohne Rechte: %d", path, w.Code)
		}
	}
}

func TestPreviewIsARealPDFAndStoresNothing(t *testing.T) {
	h := newHarness(true)
	h.details.logo, h.details.me = logo(t, 200), &domain.Contact{Name: "Lena Beispiel"}
	settings := h.layout(t).Data.Settings
	for _, kind := range domain.LayoutTypes {
		w := h.as("POST", "/api/v1/invoices/layouts/preview", map[string]any{"document": kind, "settings": settings})
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF-")) {
			t.Fatalf("%s: %d %s", kind, w.Code, w.Header())
		}
	}
	if len(h.store.layouts.records)+len(h.store.layouts.documents)+len(h.store.sequences) != 0 {
		t.Error("die Vorschau hat etwas gespeichert")
	}
	h.details.fail = errors.New("offline") // Ansicht geht auch ohne die anderen Dienste
	if w := h.as("POST", "/api/v1/invoices/layouts/preview", map[string]any{"document": "invoice", "settings": settings}); w.Code != http.StatusOK {
		t.Errorf("Vorschau ohne Logo: %d", w.Code)
	}
	if w := h.as("POST", "/api/v1/invoices/layouts/preview", map[string]any{"document": "bon", "settings": settings}); w.Code != http.StatusBadRequest {
		t.Errorf("unbekannte Belegart: %d", w.Code)
	}
}

// Nach dem Abschluss ändern weder neue Gestaltung noch neues Logo oder neue Firmendaten das PDF.
func TestFinalizedInvoiceKeepsItsLook(t *testing.T) {
	h := newHarness(true)
	h.details.logo = logo(t, 200)
	inv := h.seedInvoice(domain.StatusDraft)
	h.seedInvoiceItem(inv.ID)
	pdf := "/api/v1/invoices/" + inv.ID.String() + "/pdf"
	h.details.fail = errors.New("offline")
	if w := h.as("POST", "/api/v1/invoices/"+inv.ID.String()+"/finalize", nil); w.Code < 500 || h.store.invoices[inv.ID].Status != domain.StatusDraft || len(h.store.sequences) != 0 {
		t.Fatalf("Abschluss trotz fehlendem Logo: %d", w.Code)
	}
	h.details.fail = nil
	if w := h.as("POST", "/api/v1/invoices/"+inv.ID.String()+"/finalize", nil); w.Code != http.StatusOK {
		t.Fatalf("Abschluss: %d %s", w.Code, w.Body)
	}
	before := h.as("GET", pdf, nil)
	answer := h.layout(t)
	answer.Data.Settings["style"].(map[string]any)["accent_color"] = "#00FF00"
	answer.Data.Settings["style"].(map[string]any)["font"] = "carlito"
	decodeInto(t, h.as("PUT", "/api/v1/invoices/layouts", map[string]any{"revision": 0, "settings": answer.Data.Settings}), http.StatusOK, &answer)
	h.details.logo, h.company.issuer.Name = logo(t, 50), "Neuer Name"
	h.details.fail = errors.New("offline")
	if after := h.as("GET", pdf, nil); after.Code != http.StatusOK || !bytes.Equal(before.Body.Bytes(), after.Body.Bytes()) {
		t.Fatal("das PDF der abgeschlossenen Rechnung hat sich geändert")
	}
}

var volatileDates = regexp.MustCompile(`D:\d{14}`)

// Rechnungen, Angebote und Mahnungen aus der Zeit vor dieser Funktion sehen aus wie bisher.
func TestOlderDocumentsKeepTheFormerLook(t *testing.T) {
	h := newHarness(true)
	inv := h.seedInvoice(domain.StatusFinalized)
	item := h.seedInvoiceItem(inv.ID)
	issuer := h.company.issuer
	stored := h.store.invoices[inv.ID]
	stored.Issuer = &issuer
	h.store.invoices[inv.ID] = stored
	var expected bytes.Buffer
	if err := application.GenerateInvoicePDF(&expected, application.InvoicePDFData{Invoice: &stored, Items: []*domain.InvoiceItem{item}, Company: issuer}); err != nil {
		t.Fatal(err)
	}
	w := h.as("GET", "/api/v1/invoices/"+inv.ID.String()+"/pdf", nil)
	if !bytes.Equal(volatileDates.ReplaceAll(expected.Bytes(), nil), volatileDates.ReplaceAll(w.Body.Bytes(), nil)) {
		t.Error("ältere Rechnung sieht anders aus")
	}

	q := h.seedQuote(domain.QuoteStatusSent)
	h.seedQuoteItem(q.ID)
	shared := h.store.quotes[q.ID]
	shared.Issuer = &issuer
	h.store.quotes[q.ID] = shared
	before := h.as("GET", "/api/v1/quotes/"+q.ID.String()+"/pdf", nil)
	if !bytes.Contains(before.Body.Bytes(), []byte("/BaseFont /Helvetica")) {
		t.Error("älteres Angebot sieht anders aus")
	}
}

func TestSharedQuoteIsFrozenUntilDraftAgain(t *testing.T) {
	h := newHarness(true)
	q := h.seedQuote(domain.QuoteStatusDraft)
	h.seedQuoteItem(q.ID)
	base := "/api/v1/quotes/" + q.ID.String()
	if w := h.as("POST", base+"/share", nil); w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("teilen: %d %s", w.Code, w.Body)
	}
	before := h.as("GET", base+"/pdf", nil).Body.Bytes()
	h.details.logo = logo(t, 9)
	after := h.as("GET", base+"/pdf", nil).Body.Bytes()
	if !bytes.Equal(volatileDates.ReplaceAll(before, nil), volatileDates.ReplaceAll(after, nil)) {
		t.Error("geteiltes Angebot hat sich geändert")
	}
	if w := h.as("PATCH", base+"/status", map[string]any{"status": "draft"}); w.Code != http.StatusOK || len(h.store.layouts.frozen) != 0 {
		t.Fatalf("zurück in den Entwurf: %d %s", w.Code, w.Body)
	}
}

func TestSentDunningLetterIsKept(t *testing.T) {
	h := newHarness(true)
	inv := h.seedInvoice(domain.StatusFinalized)
	issuer := h.company.issuer
	stored := h.store.invoices[inv.ID]
	stored.Issuer = &issuer
	h.store.invoices[inv.ID] = stored
	var created struct{ Data domain.DunningEntry }
	decodeInto(t, h.as("POST", "/api/v1/dunning/send-reminder", map[string]any{"invoice_id": inv.ID, "level": "reminder", "delivery": "manual"}), http.StatusCreated, &created)
	path := "/api/v1/dunning/entries/" + created.Data.ID.String() + "/pdf"
	before := h.as("GET", path, nil)
	if before.Code != http.StatusOK || len(h.store.layouts.letters) != 1 {
		t.Fatalf("Schreiben fehlt: %d %s", before.Code, before.Body)
	}
	h.details.logo, h.company.issuer.Name = logo(t, 9), "Neuer Name"
	if !bytes.Equal(before.Body.Bytes(), h.as("GET", path, nil).Body.Bytes()) {
		t.Error("versendete Mahnung hat sich geändert")
	}
}

func TestAuthorIsRecorded(t *testing.T) {
	h := newHarness(true)
	h.details.me = &domain.Contact{Name: "Lena Beispiel", Phone: "1", Email: "lena@example.com"}
	body := map[string]any{"customer_name": "Kunde", "invoice_date": day(0), "due_date": day(14), "items": []map[string]any{{"description": "Kabel", "quantity": 1, "unit": "Stück", "unit_price": 100, "vat_rate": 1900}}}
	var created struct{ Data domain.Invoice }
	decodeInto(t, h.as("POST", "/api/v1/invoices", body), http.StatusCreated, &created)
	if h.store.layouts.authors[created.Data.ID].Name != "Lena Beispiel" {
		t.Errorf("Ersteller fehlt: %+v", h.store.layouts.authors)
	}
	h.details.fail = errors.New("offline") // darf das Anlegen nicht verhindern
	if w := h.as("POST", "/api/v1/invoices", body); w.Code != http.StatusCreated {
		t.Errorf("Anlegen: %d", w.Code)
	}
}

func TestBusinessDocuments(t *testing.T) {
	h := newHarness(true)
	project, customer := uuid.New(), uuid.New()
	h.details.project = &application.ProjectDetails{Name: "Sommerfest", CustomerID: &customer}
	h.details.customer = &application.CustomerDetails{Name: "Kunde GmbH", Number: "K-1", BillingAddress: "Weg 1\n12345 Ort"}
	create := func(body map[string]any) *httptest.ResponseRecorder {
		if body["request_id"] == nil {
			body["request_id"] = uuid.New()
		}
		return h.as("POST", "/api/v1/invoices/documents", body)
	}
	var answer struct{ Data domain.BusinessDocument }

	if w := create(map[string]any{"kind": "delivery_note", "project_id": project}); w.Code != http.StatusBadRequest {
		t.Errorf("Lieferschein ohne Material: %d", w.Code)
	}
	h.details.devices = []application.Device{{Name: "Mischpult", Serial: "SN-1", Planned: 1}}
	if w := create(map[string]any{"kind": "return_note", "project_id": project}); w.Code != http.StatusBadRequest {
		t.Errorf("Rückgabe vor Ausgabe: %d", w.Code)
	}
	if len(h.store.sequences) != 0 {
		t.Errorf("Nummern verbraucht: %v", h.store.sequences)
	}
	request := map[string]any{"kind": "delivery_note", "project_id": project, "request_id": uuid.New()}
	decodeInto(t, create(request), http.StatusCreated, &answer)
	first := answer.Data
	if !regexp.MustCompile(`^LS-\d{4}-00001$`).MatchString(first.Number) || first.CustomerName != "Kunde GmbH" {
		t.Errorf("Lieferschein: %+v", first)
	}
	decodeInto(t, create(request), http.StatusCreated, &answer)
	if answer.Data.ID != first.ID || len(h.store.layouts.documents) != 1 {
		t.Error("wiederholte Anfrage erzeugt einen zweiten Beleg")
	}
	path := "/api/v1/invoices/documents/" + first.ID.String() + "/pdf"
	before := h.as("GET", path, nil)
	h.details.devices[0].Name, h.details.logo = "Anderes", logo(t, 7)
	if before.Code != http.StatusOK || !bytes.Equal(before.Body.Bytes(), h.as("GET", path, nil).Body.Bytes()) {
		t.Error("Lieferschein ist nicht unverändert abrufbar")
	}

	q := h.seedQuote(domain.QuoteStatusSent)
	h.seedQuoteItem(q.ID)
	if w := create(map[string]any{"kind": "order_confirmation", "quote_id": q.ID}); w.Code != http.StatusConflict {
		t.Errorf("Bestätigung ohne Annahme: %d", w.Code)
	}
	accepted := h.store.quotes[q.ID]
	accepted.Status, accepted.ProjectID = domain.QuoteStatusAccepted, &project
	h.store.quotes[q.ID] = accepted
	decodeInto(t, create(map[string]any{"kind": "order_confirmation", "project_id": project}), http.StatusCreated, &answer)
	if answer.Data.QuoteID == nil || *answer.Data.QuoteID != q.ID || answer.Data.Number[:3] != "AB-" {
		t.Errorf("Auftragsbestätigung: %+v", answer.Data)
	}
	var list struct{ Data []domain.BusinessDocument }
	decodeInto(t, h.as("GET", "/api/v1/invoices/documents?project_id="+project.String(), nil), http.StatusOK, &list)
	if len(list.Data) != 2 {
		t.Errorf("Liste: %+v", list.Data)
	}
	for _, role := range []string{"viewer", "user"} {
		as := func(method, path string, body any) *httptest.ResponseRecorder {
			req := testutil.NewJSONRequest(method, path, body)
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), h.tenantID, "lager@test.de", role))
			return h.do(req)
		}
		decodeInto(t, as("GET", "/api/v1/invoices/documents?project_id="+project.String(), nil), http.StatusOK, &list)
		if len(list.Data) != 1 || list.Data[0].Kind != domain.LayoutDeliveryNote {
			t.Errorf("%s sieht: %+v", role, list.Data)
		}
		if a, b := as("GET", path, nil).Code, as("GET", "/api/v1/invoices/documents/"+answer.Data.ID.String()+"/pdf", nil).Code; a != http.StatusOK || b != http.StatusForbidden {
			t.Errorf("%s: Lieferschein %d, Auftragsbestätigung %d", role, a, b)
		}
		want := map[string]int{"user": http.StatusCreated, "viewer": http.StatusForbidden}[role]
		if w := as("POST", "/api/v1/invoices/documents", map[string]any{"kind": "delivery_note", "project_id": project, "request_id": uuid.New()}); w.Code != want {
			t.Errorf("%s erstellt Lieferschein: %d", role, w.Code)
		}
		if w := as("POST", "/api/v1/invoices/documents", map[string]any{"kind": "order_confirmation", "project_id": project, "request_id": uuid.New()}); w.Code != http.StatusForbidden {
			t.Errorf("%s erstellt Auftragsbestätigung: %d", role, w.Code)
		}
	}
	if w := h.as("GET", "/api/v1/invoices/documents", nil); w.Code != http.StatusBadRequest {
		t.Errorf("Liste ohne Bezug: %d", w.Code)
	}
	if w := create(map[string]any{"kind": "invoice", "project_id": project}); w.Code != http.StatusBadRequest {
		t.Errorf("fremde Belegart: %d", w.Code)
	}
}
