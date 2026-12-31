// Package einvoice schreibt und liest elektronische Rechnungen nach EN 16931:
// XRechnung und ZUGFeRD/Factur-X in der Syntax UN/CEFACT CII, beim Lesen auch UBL.
package einvoice

// Formate einer ausgehenden Rechnung.
const (
	FormatZUGFeRD   = "zugferd"
	FormatXRechnung = "xrechnung"
)

// Kennungen der Spezifikation (BT-24) und des Geschäftsprozesses (BT-23).
const (
	guidelineEN16931   = "urn:cen.eu:en16931:2017"
	guidelineXRechnung = guidelineEN16931 + "#compliant#urn:xeinkauf.de:kosit:xrechnung_3.0"
	businessProcess    = "urn:fdc:peppol.eu:2017:poacc:billing:01:1.0"
)

// Belegarten (BT-3, UNTDID 1001).
const (
	TypePartial    = "326"
	TypeInvoice    = "380"
	TypeCreditNote = "381"
	TypeCorrected  = "384"
	TypePrepayment = "386"
)

// Steuerkategorien (BT-118, UNTDID 5305).
const (
	TaxStandard       = "S"  // regulärer Steuersatz, auch ermäßigt
	TaxZero           = "Z"  // Nullsteuersatz, etwa § 12 Abs. 3 UStG
	TaxExempt         = "E"  // steuerfrei, mit Grund
	TaxReverseCharge  = "AE" // Steuerschuldnerschaft des Leistungsempfängers
	TaxIntraCommunity = "K"  // innergemeinschaftliche Lieferung
	TaxExport         = "G"  // Ausfuhrlieferung
	TaxOutsideScope   = "O"  // im Inland nicht steuerbar
)

// Zahlungsarten (BT-81, UNTDID 4461), soweit CrateDesk sie anbietet.
const (
	PayUndefined    = "1" // Gutschrift und Storno: keine Zahlung an den Rechnungssteller
	PayCash         = "10"
	PaySepaTransfer = "58"
	PayOnline       = "68"
	PayClearing     = "97"
)

// Document ist der Inhalt einer E-Rechnung. Beträge sind Cent, Prozentwerte
// Hundertstel Prozent; Mengen und Einzelpreise sind Dezimalzahlen als Text, weil
// fremde Rechnungen dort mehr als zwei Nachkommastellen verwenden.
type Document struct {
	Format         string      `json:"-"`
	Syntax         string      `json:"syntax"`
	Guideline      string      `json:"guideline"`
	Number         string      `json:"number"`
	TypeCode       string      `json:"type_code"`
	IssueDate      string      `json:"issue_date"`
	DueDate        string      `json:"due_date"`
	DeliveryDate   string      `json:"delivery_date"`
	Currency       string      `json:"currency"`
	BuyerReference string      `json:"buyer_reference"`
	OrderReference string      `json:"order_reference"`
	Notes          []string    `json:"notes"`
	Terms          string      `json:"terms"`
	Seller         Party       `json:"seller"`
	Buyer          Party       `json:"buyer"`
	Preceding      []Reference `json:"preceding"`
	Payment        Payment     `json:"payment"`
	Lines          []Line      `json:"lines"`
	Allowances     []Allowance `json:"allowances"`
	Taxes          []Tax       `json:"taxes"`
	Totals         Totals      `json:"totals"`
	Attachments    []string    `json:"attachments"`
}

// Party ist Verkäufer oder Käufer.
type Party struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	LegalID       string `json:"legal_id"`
	LegalInfo     string `json:"legal_info"`
	Street        string `json:"street"`
	Extra         string `json:"extra"`
	Zip           string `json:"zip"`
	City          string `json:"city"`
	Country       string `json:"country"`
	VatID         string `json:"vat_id"`
	TaxNumber     string `json:"tax_number"`
	ContactName   string `json:"contact_name"`
	ContactPhone  string `json:"contact_phone"`
	ContactEmail  string `json:"contact_email"`
	Address       string `json:"electronic_address"`
	AddressScheme string `json:"electronic_address_scheme"`
}

// Reference verweist auf eine frühere Rechnung (BG-3).
type Reference struct {
	Number string `json:"number"`
	Date   string `json:"date"`
}

// Payment beschreibt den Zahlungsweg (BG-16).
type Payment struct {
	Code        string `json:"code"`
	Reference   string `json:"reference"`
	IBAN        string `json:"iban"`
	AccountName string `json:"account_name"`
	BIC         string `json:"bic"`
}

// Line ist eine Rechnungsposition (BG-25).
type Line struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Quantity    string      `json:"quantity"`
	UnitCode    string      `json:"unit_code"`
	UnitPrice   string      `json:"unit_price"`
	Category    string      `json:"category"`
	Rate        int64       `json:"rate"`
	Allowances  []Allowance `json:"allowances"`
	Net         int64       `json:"net"`
}

// Allowance ist ein Nachlass oder Zuschlag (BG-20, BG-21, BG-27, BG-28).
type Allowance struct {
	Charge   bool   `json:"charge"`
	Percent  int64  `json:"percent"`
	Base     int64  `json:"base"`
	Amount   int64  `json:"amount"`
	Reason   string `json:"reason"`
	Category string `json:"category"`
	Rate     int64  `json:"rate"`
}

// Tax ist eine Zeile der Steueraufschlüsselung (BG-23).
type Tax struct {
	Category   string `json:"category"`
	Rate       int64  `json:"rate"`
	Basis      int64  `json:"basis"`
	Amount     int64  `json:"amount"`
	Reason     string `json:"reason"`
	ReasonCode string `json:"reason_code"`
}

// Totals sind die Belegsummen (BG-22).
type Totals struct {
	Lines      int64 `json:"lines"`
	Charges    int64 `json:"charges"`
	Allowances int64 `json:"allowances"`
	Net        int64 `json:"net"`
	Vat        int64 `json:"vat"`
	Gross      int64 `json:"gross"`
	Prepaid    int64 `json:"prepaid"`
	Rounding   int64 `json:"rounding"`
	Payable    int64 `json:"payable"`
}
