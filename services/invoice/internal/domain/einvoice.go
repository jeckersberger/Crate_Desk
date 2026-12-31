package domain

import (
	"regexp"
	"strings"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
)

// EInvoiceData sind die Kopfangaben, die erst die E-Rechnung braucht. Teil- und
// Stornorechnungen übernehmen sie vollständig aus dem Original.
type EInvoiceData struct {
	Language                        string `json:"language"`         // Sprache von PDF und E-Mail; das XML bleibt deutsch
	EInvoiceFormat                  string `json:"e_invoice_format"` // leer (nur PDF), zugferd oder xrechnung
	CustomerStreet                  string `json:"customer_street"`
	CustomerAddressExtra            string `json:"customer_address_extra"`
	CustomerZip                     string `json:"customer_zip"`
	CustomerCity                    string `json:"customer_city"`
	CustomerCountry                 string `json:"customer_country"` // ISO 3166
	CustomerElectronicAddress       string `json:"customer_electronic_address"`
	CustomerElectronicAddressScheme string `json:"customer_electronic_address_scheme"`
	LeitwegID                       string `json:"leitweg_id"`
	CustomerReference               string `json:"customer_reference"`
	PurchaseOrderNumber             string `json:"purchase_order_number"`
	PaymentMeansCode                string `json:"payment_means_code"` // UNTDID 4461
	TaxExemptionCategory            string `json:"tax_exemption_category"`
	TaxExemptionReason              string `json:"tax_exemption_reason"`
}

// ReverseChargePlace ist der Ort der Besteuerung bei Reverse Charge. Er bestimmt Erlöskonto, Steuerkategorie
// und Hinweistext gemeinsam, damit Buchung und E-Rechnung nicht auseinanderlaufen.
type ReverseChargePlace int

const (
	ReverseDomestic     ReverseChargePlace = iota // § 13b UStG, Kunde schuldet die Steuer in Deutschland
	ReverseEU                                     // sonstige Leistung, Kunde schuldet die Steuer in seinem EU-Land
	ReverseThirdCountry                           // im Drittland steuerbar, in Deutschland nicht steuerbar
)

// Ländervorsatz der USt-IdNr. anderer EU-Staaten (Griechenland nutzt EL). Nordirland
// (XI) gehört nur bei Warenlieferungen dazu, bei Leistungen ist es Drittland.
const euVatPrefixes = " AT BE BG CY CZ DK EE EL ES FI FR HR HU IE IT LT LU LV MT NL PL PT RO SE SI SK "

// ReversePlace leitet den Ort aus der USt-IdNr. des Kunden ab. Nur ohne USt-IdNr.,
// etwa bei Kunden in den USA, entscheidet das Land der Anschrift.
func (inv *Invoice) ReversePlace() ReverseChargePlace {
	prefix := einvoice.NormalizeVatID(inv.CustomerVatID)
	if len(prefix) < 2 {
		prefix = strings.Replace(inv.CustomerCountry, "GR", "EL", 1)
	}
	switch {
	case len(prefix) < 2 || strings.HasPrefix(prefix, "DE"):
		return ReverseDomestic
	case strings.Contains(euVatPrefixes, " "+prefix[:2]+" "):
		return ReverseEU
	default:
		return ReverseThirdCountry
	}
}

// Steuerhinweise für PDF und E-Rechnung.
const (
	NoteSmallBusiness = "Gemäß § 19 UStG wird keine Umsatzsteuer berechnet."
	NoteReverseCharge = "Steuerschuldnerschaft des Leistungsempfängers (Reverse Charge)."
	NoteThirdCountry  = "Die Leistung ist im Inland nicht steuerbar (§ 3a Abs. 2 UStG)."
)

// TaxTreatment ist die steuerliche Einordnung eines Steuersatzes der Rechnung.
type TaxTreatment struct{ Category, Note, ReasonCode string }

// Hinweise für Positionen ohne Umsatzsteuer; "E" verlangt einen eigenen Grund.
var exemptions = map[string]TaxTreatment{
	einvoice.TaxExempt:         {Category: einvoice.TaxExempt},
	einvoice.TaxZero:           {Category: einvoice.TaxZero, Note: "Umsatzsteuersatz 0 % (§ 12 Abs. 3 UStG)."},
	einvoice.TaxExport:         {einvoice.TaxExport, "Steuerfreie Ausfuhrlieferung (§ 4 Nr. 1 Buchst. a UStG).", "VATEX-EU-G"},
	einvoice.TaxIntraCommunity: {einvoice.TaxIntraCommunity, "Steuerfreie innergemeinschaftliche Lieferung (§ 4 Nr. 1 Buchst. b UStG).", "VATEX-EU-IC"},
	einvoice.TaxOutsideScope:   {einvoice.TaxOutsideScope, "Die Leistung ist im Inland nicht steuerbar.", "VATEX-EU-O"},
}

// ValidExemption prüft eine wählbare Steuerkategorie für 0 %.
func ValidExemption(category string) bool {
	_, ok := exemptions[category]
	return ok
}

// Treatment ordnet einen Steuersatz ein. Eine leere Kategorie heißt: 0 % ohne
// Angabe, warum keine Steuer anfällt.
func (inv *Invoice) Treatment(rate int64) TaxTreatment {
	switch {
	case inv.Kleinunternehmer:
		return TaxTreatment{Category: einvoice.TaxExempt, Note: NoteSmallBusiness}
	case inv.IsReverseCharge && inv.ReversePlace() == ReverseThirdCountry:
		return TaxTreatment{einvoice.TaxOutsideScope, NoteThirdCountry, "VATEX-EU-O"}
	case inv.IsReverseCharge:
		return TaxTreatment{einvoice.TaxReverseCharge, NoteReverseCharge, "VATEX-EU-AE"}
	case rate > 0:
		return TaxTreatment{Category: einvoice.TaxStandard}
	}
	treatment := exemptions[inv.TaxExemptionCategory]
	if inv.TaxExemptionReason != "" {
		treatment.Note = inv.TaxExemptionReason
	}
	return treatment
}

// TaxNoteFor ist der Hinweis zu Positionen ohne Umsatzsteuer; leer, wenn alle
// Positionen besteuert sind.
func (inv *Invoice) TaxNoteFor(groups []VatGroup) string {
	for _, group := range groups {
		if group.Rate == 0 {
			return inv.Treatment(0).Note
		}
	}
	return ""
}

// ComposeAddress schreibt die getrennten Angaben als gedruckte Anschrift.
func (inv *Invoice) ComposeAddress() {
	country := ""
	if inv.CustomerCountry != "DE" {
		country = einvoice.CountryName(inv.CustomerCountry)
	}
	lines := []string{}
	for _, line := range []string{inv.CustomerAddressExtra, inv.CustomerStreet, strings.TrimSpace(inv.CustomerZip + " " + inv.CustomerCity), country} {
		if line != "" {
			lines = append(lines, line)
		}
	}
	inv.CustomerAddress = strings.Join(lines, "\n")
}

// HasStructuredAddress meldet, ob die getrennten Felder benutzt werden. Das Land
// allein zählt nicht, weil es im Formular vorbelegt ist.
func (inv *Invoice) HasStructuredAddress() bool {
	return inv.CustomerStreet+inv.CustomerAddressExtra+inv.CustomerZip+inv.CustomerCity != ""
}

var placePattern = regexp.MustCompile(`^(\d{4,5}) +(\S.*)$`)

// SplitAddress teilt einen Anschriftstext in Felder auf, wenn das eindeutig ist:
// Zusatz, Straße, PLZ und Ort, wahlweise Land. Sonst bleiben die Felder leer.
func (inv *Invoice) SplitAddress() {
	lines := []string{}
	for _, line := range strings.Split(inv.CustomerAddress, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	country := ""
	if len(lines) > 2 {
		if country = einvoice.CountryCode(lines[len(lines)-1]); country != "" {
			lines = lines[:len(lines)-1]
		}
	}
	if len(lines) < 2 {
		return
	}
	place := placePattern.FindStringSubmatch(lines[len(lines)-1])
	if place == nil || country == "" && len(place[1]) != 5 {
		return
	}
	if country == "" {
		country = "DE"
	}
	inv.CustomerStreet, inv.CustomerZip, inv.CustomerCity, inv.CustomerCountry = lines[len(lines)-2], place[1], place[2], country
	inv.CustomerAddressExtra = strings.Join(lines[:len(lines)-2], ", ")
}
