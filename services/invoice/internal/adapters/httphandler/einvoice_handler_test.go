package httphandler_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func createdID(t *testing.T, body []byte) string {
	t.Helper()
	var response struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Data.ID == "" {
		t.Fatalf("Antwort: %s", body)
	}
	return response.Data.ID
}

func TestEInvoiceEndpoints(t *testing.T) {
	h := newTestHarness()
	body := map[string]any{
		"customer_name": "Stadt Muster", "customer_street": "Rathausplatz 1", "customer_zip": "12345", "customer_city": "Musterstadt",
		"leitweg_id": "04011000-1234512345-06", "e_invoice_format": "xrechnung",
		"items": []map[string]any{{"description": "Lautsprecher", "quantity": 2, "unit_price": 5000}},
	}
	w := h.as("POST", "/api/v1/invoices", body)
	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, `"customer_address":"Rathausplatz 1\n12345 Musterstadt"`)
	path := "/api/v1/invoices/" + createdID(t, w.Body.Bytes())

	// Der Testfirma fehlen noch Angaben; alle werden auf einmal genannt.
	w = h.as("GET", path+"/e-invoice/check", nil)
	testutil.AssertStatus(t, w, 200)
	for _, part := range []string{"Ansprechpartner", "IBAN", "Land der eigenen Firma"} {
		testutil.AssertBodyContains(t, w, part)
	}
	testutil.AssertStatus(t, h.as("POST", path+"/finalize", nil), 400)
	testutil.AssertStatus(t, h.as("GET", path+"/e-invoice", nil), 404)

	h.company.issuer = domain.Issuer{Name: "Testfirma"}
	w = h.as("GET", path+"/e-invoice/check", nil)
	for _, part := range []string{"vollständige Anschrift der eigenen Firma", "Steuernummer oder USt-IdNr. der eigenen Firma"} {
		testutil.AssertBodyContains(t, w, part)
	}

	h.company.issuer = domain.Issuer{Name: "Testfirma", Street: "Musterweg 1", Zip: "12345", City: "Musterstadt", Country: "DE", Phone: "030 123456",
		Email: "firma@example.com", TaxNumber: "12/345/67890", ContactName: "Erika Muster", IBAN: "DE02120300000000202051"}
	w = h.as("GET", path+"/e-invoice/check", nil)
	testutil.AssertBodyContains(t, w, `"missing":[]`)
	testutil.AssertStatus(t, h.as("POST", path+"/finalize", nil), 200)

	request := testutil.NewJSONRequest("GET", path+"/e-invoice", nil)
	request.Header.Set("Authorization", "Bearer "+h.viewerToken())
	testutil.AssertStatus(t, h.do(request), 403)
	request = testutil.NewJSONRequest("GET", path+"/e-invoice", nil)
	request.Header.Set("Authorization", "Bearer "+h.managerToken())
	w = h.do(request)
	testutil.AssertStatus(t, w, 200)
	if w.Header().Get("Content-Type") != "application/xml" || !strings.Contains(w.Header().Get("Content-Disposition"), `.xml"`) || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("Kopfzeilen: %v", w.Header())
	}
	testutil.AssertBodyContains(t, w, "<ram:BuyerReference>04011000-1234512345-06</ram:BuyerReference>")

	foreign := testutil.NewJSONRequest("GET", path+"/e-invoice", nil)
	foreign.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "a@b.de", "admin"))
	testutil.AssertStatus(t, h.do(foreign), 404)

	body["leitweg_id"] = "04011000-1234512345-07"
	testutil.AssertStatus(t, h.as("POST", "/api/v1/invoices", body), 400)
}

func TestXRechnungMailCarriesXML(t *testing.T) {
	h := newTestHarness()
	inv := h.seedInvoice(domain.StatusFinalized)
	h.seedInvoiceItem(inv.ID)
	inv.EInvoiceFormat, inv.EInvoiceXML = "xrechnung", []byte("<rechnung/>")
	h.store.invoices[inv.ID] = *inv
	testutil.AssertStatus(t, h.as("POST", "/api/v1/invoices/"+inv.ID.String()+"/send", nil), 200)
	attachments := h.mailer.sent[0].Attachments
	if len(attachments) != 2 || attachments[0].MimeType != "application/xml" || string(attachments[0].Data) != "<rechnung/>" || attachments[1].Filename != "RE-2026-00001.pdf" {
		t.Fatalf("Anhänge: %+v", attachments)
	}
}
