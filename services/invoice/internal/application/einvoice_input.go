package application

import (
	"strings"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// EInvoiceUpdate ändert die Angaben zur E-Rechnung; nicht gesendete Felder bleiben.
type EInvoiceUpdate struct {
	Language                        *string `json:"language"`
	EInvoiceFormat                  *string `json:"e_invoice_format"`
	CustomerStreet                  *string `json:"customer_street"`
	CustomerAddressExtra            *string `json:"customer_address_extra"`
	CustomerZip                     *string `json:"customer_zip"`
	CustomerCity                    *string `json:"customer_city"`
	CustomerCountry                 *string `json:"customer_country"`
	CustomerElectronicAddress       *string `json:"customer_electronic_address"`
	CustomerElectronicAddressScheme *string `json:"customer_electronic_address_scheme"`
	LeitwegID                       *string `json:"leitweg_id"`
	CustomerReference               *string `json:"customer_reference"`
	PurchaseOrderNumber             *string `json:"purchase_order_number"`
	PaymentMeansCode                *string `json:"payment_means_code"`
	TaxExemptionCategory            *string `json:"tax_exemption_category"`
	TaxExemptionReason              *string `json:"tax_exemption_reason"`
}

// apply übernimmt die Angaben. Wer nur den Anschriftstext sendet, ersetzt damit
// auch die getrennten Felder.
func (u EInvoiceUpdate) apply(inv *domain.Invoice, address *string) {
	if address != nil {
		if u.CustomerStreet == nil && u.CustomerAddressExtra == nil && u.CustomerZip == nil && u.CustomerCity == nil {
			inv.CustomerStreet, inv.CustomerAddressExtra, inv.CustomerZip, inv.CustomerCity = "", "", "", ""
		}
		inv.CustomerAddress = *address
	}
	pick(&inv.Language, u.Language)
	pick(&inv.EInvoiceFormat, u.EInvoiceFormat)
	pick(&inv.CustomerStreet, u.CustomerStreet)
	pick(&inv.CustomerAddressExtra, u.CustomerAddressExtra)
	pick(&inv.CustomerZip, u.CustomerZip)
	pick(&inv.CustomerCity, u.CustomerCity)
	pick(&inv.CustomerCountry, u.CustomerCountry)
	pick(&inv.CustomerElectronicAddress, u.CustomerElectronicAddress)
	pick(&inv.CustomerElectronicAddressScheme, u.CustomerElectronicAddressScheme)
	pick(&inv.LeitwegID, u.LeitwegID)
	pick(&inv.CustomerReference, u.CustomerReference)
	pick(&inv.PurchaseOrderNumber, u.PurchaseOrderNumber)
	pick(&inv.PaymentMeansCode, u.PaymentMeansCode)
	pick(&inv.TaxExemptionCategory, u.TaxExemptionCategory)
	pick(&inv.TaxExemptionReason, u.TaxExemptionReason)
}

// Zahlungsarten auf der Rechnung. Lastschrift und Kartenzahlung fehlen, weil die
// E-Rechnung dafür Mandats- und Kartendaten verlangt, die es hier nicht gibt.
var paymentMeans = map[string]bool{
	einvoice.PaySepaTransfer: true, einvoice.PayCash: true, einvoice.PayOnline: true, einvoice.PayClearing: true,
}

// normalizeEInvoice bereinigt und prüft die Angaben. Fehlen darf hier noch alles;
// Vollständigkeit verlangt erst der Abschluss.
func normalizeEInvoice(inv *domain.Invoice) error {
	data := &inv.EInvoiceData
	if err := documentLanguage(&data.Language); err != nil {
		return err
	}
	for _, field := range []struct {
		label string
		value *string
		limit int
	}{
		{"Die Straße", &data.CustomerStreet, 200}, {"Der Adresszusatz", &data.CustomerAddressExtra, 200},
		{"Die Postleitzahl", &data.CustomerZip, 20}, {"Der Ort", &data.CustomerCity, 100},
		{"Die elektronische Adresse", &data.CustomerElectronicAddress, 255},
		{"Die Kennung der elektronischen Adresse", &data.CustomerElectronicAddressScheme, 4},
		{"Die Leitweg-ID", &data.LeitwegID, 46}, {"Die Kundenreferenz", &data.CustomerReference, 100},
		{"Die Bestellnummer", &data.PurchaseOrderNumber, 100}, {"Der Grund der Steuerbefreiung", &data.TaxExemptionReason, maxShortLength},
	} {
		*field.value = strings.TrimSpace(*field.value)
		if err := validateLength(field.label, *field.value, field.limit); err != nil {
			return err
		}
	}
	if inv.InvoiceType == domain.InvoiceTypeProforma {
		data.EInvoiceFormat = "" // keine Rechnung im Sinne des Gesetzes
	}
	switch data.EInvoiceFormat {
	case "", einvoice.FormatZUGFeRD, einvoice.FormatXRechnung:
	default:
		return badRequest("Das Format der E-Rechnung ist unbekannt.")
	}
	if data.PaymentMeansCode == "" {
		data.PaymentMeansCode = einvoice.PaySepaTransfer
	}
	if !paymentMeans[data.PaymentMeansCode] {
		return badRequest("Die Zahlungsart ist unbekannt.")
	}
	if country := strings.TrimSpace(data.CustomerCountry); country != "" {
		if data.CustomerCountry = einvoice.CountryCode(country); data.CustomerCountry == "" {
			return badRequest("Das Land des Kunden ist unbekannt.")
		}
	}
	if inv.HasStructuredAddress() {
		if data.CustomerCountry == "" {
			data.CustomerCountry = "DE"
		}
		inv.ComposeAddress()
	}
	if data.LeitwegID != "" && !einvoice.ValidLeitwegID(data.LeitwegID) {
		return badRequest("Die Leitweg-ID ist ungültig. Bitte Aufbau und Prüfziffer prüfen, Beispiel: 04011000-1234512345-06.")
	}
	if data.TaxExemptionCategory != "" && !domain.ValidExemption(data.TaxExemptionCategory) {
		return badRequest("Die Steuerkategorie ist unbekannt.")
	}
	if data.TaxExemptionCategory == "" {
		data.TaxExemptionReason = ""
	}
	return normalizeElectronicAddress(data)
}

func normalizeElectronicAddress(data *domain.EInvoiceData) error {
	data.CustomerElectronicAddressScheme = strings.ToUpper(data.CustomerElectronicAddressScheme)
	switch {
	case data.CustomerElectronicAddress == "":
		data.CustomerElectronicAddressScheme = ""
		return nil
	case data.CustomerElectronicAddressScheme == "" && strings.Contains(data.CustomerElectronicAddress, "@"):
		data.CustomerElectronicAddressScheme = einvoice.SchemeEmail
	case !einvoice.KnownAddressScheme(data.CustomerElectronicAddressScheme):
		return badRequest("Bitte zur elektronischen Adresse eine gültige Kennung angeben, zum Beispiel EM für E-Mail.")
	}
	if data.CustomerElectronicAddressScheme == einvoice.SchemeEmail {
		return validateEmail(data.CustomerElectronicAddress)
	}
	return nil
}
