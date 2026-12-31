package clients

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
)

func TestCompanyMergesTenantAndSettings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer x" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, map[string]string{
			"/api/v1/tenants/current":                 `{"data":{"name":"Testfirma","address_street":"Weg 1","address_zip":"12345","address_city":"Ort","tax_number":"alt"}}`,
			"/api/v1/config/company.details":          `{"data":{"key":"company.details","value":{"tax_number":"neu","vat_id":"DE000000000"}}}`,
			"/api/v1/config/terms-conditions":         `{"data":{"key":"terms-conditions","value":{"text":"Es gelten unsere AGB."}}}`,
			"/api/v1/config/finance.bank_details":     `{"data":{"key":"finance.bank_details","value":{}}}`,
			"/api/v1/config/finance.kleinunternehmer": `{"data":{"key":"finance.kleinunternehmer","value":{"enabled":true}}}`,
		}[r.URL.Path])
	}))
	defer server.Close()
	issuer, err := NewCompany(server.URL).Current(context.Background(), "Bearer x")
	if err != nil {
		t.Fatal(err)
	}
	if issuer.Name != "Testfirma" || issuer.TaxNumber != "neu" || issuer.VatID != "DE000000000" || issuer.Zip != "12345" || issuer.Terms != "Es gelten unsere AGB." || !issuer.SmallBusiness {
		t.Fatalf("%+v", issuer)
	}
	if _, err := NewCompany(server.URL).Current(context.Background(), ""); err == nil {
		t.Fatal("ohne Zugriff muss ein Fehler kommen, keine Ersatzdaten")
	}
}

func TestMailerReportsRejection(t *testing.T) {
	status, body := http.StatusOK, `{"data":{"status":"accepted"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent struct {
			To          string
			Attachments []map[string]string
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil || sent.To != "a@example.com" || sent.Attachments[0]["data"] != "UERG" {
			t.Errorf("falsche Anfrage: %+v %v", sent, err)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	message := application.Mail{To: "a@example.com", Subject: "s", HTML: "h", Attachments: []application.Attachment{{Filename: "a.pdf", Data: []byte("PDF")}}}
	if err := NewMailer(server.URL).Send(context.Background(), "Bearer x", message); err != nil {
		t.Fatal(err)
	}
	status, body = http.StatusBadGateway, `{"error":{"code":"recipient_rejected"}}`
	if err := NewMailer(server.URL).Send(context.Background(), "Bearer x", message); err == nil || !strings.Contains(err.Error(), "Empfängeradresse") {
		t.Fatalf("Ablehnung nicht gemeldet: %v", err)
	}
}
