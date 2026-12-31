// Package receipt findet in einem Beleg die Angaben für eine Ausgabe. Es arbeitet
// mit festen Regeln auf diesem Server; was nicht eindeutig ist, wird gekennzeichnet.
package receipt

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/doctext"
)

// Hinweise, die der Benutzer vor dem Speichern kennen muss.
const (
	HintMixedVAT        = "mixed_vat"
	HintForeignCurrency = "foreign_currency"
	HintCreditNote      = "credit_note"
	HintReverseCharge   = "reverse_charge"
)

// VATLine ist ein Steuersatz mit seinem Anteil am Bruttobetrag in Cent.
type VATLine struct {
	Rate  int   `json:"rate"`
	Gross int64 `json:"gross"`
	VAT   int64 `json:"vat"`
}

// Result sind die gefundenen Angaben; leere Felder wurden nicht gefunden.
type Result struct {
	ExpenseType   string    `json:"expense_type"`
	Vendor        string    `json:"vendor"`
	VendorVATID   string    `json:"vendor_vat_id"`
	VendorIBAN    string    `json:"vendor_iban"`
	ReceiptNumber string    `json:"receipt_number"`
	ExpenseDate   string    `json:"expense_date"`
	DueDate       string    `json:"due_date"`
	PaidDate      string    `json:"paid_date"`
	PaymentMethod string    `json:"payment_method"`
	Amount        int64     `json:"amount"`
	VATRate       *int      `json:"vat_rate"`
	VATLines      []VATLine `json:"vat_lines"`
	// Unsure nennt die Felder, die jemand mit dem Beleg vergleichen muss.
	Unsure  []string `json:"unsure"`
	Hints   []string `json:"hints"`
	Scanned bool     `json:"scanned"`
}

func (r *Result) unsure(fields ...string) {
	for _, field := range fields {
		if !slices.Contains(r.Unsure, field) {
			r.Unsure = append(r.Unsure, field)
		}
	}
}

// Sure nimmt die Kennzeichnung eines Feldes zurück.
func (r *Result) Sure(field string) {
	r.Unsure = slices.DeleteFunc(r.Unsure, func(name string) bool { return name == field })
}

func (r *Result) hint(code string) { r.Hints = append(r.Hints, code) }

// legible ist die Erkennungssicherheit, ab der ein Wort als richtig gelesen gilt.
const legible = 80

// page ist ein Beleg mit den Zeilen in Kleinschreibung für die Suche nach Stichwörtern.
// lower ist gleich lang wie der Originaltext, sodass Fundstellen übertragbar sind.
type page struct {
	lines   []doctext.Line
	lower   []string
	all     string
	scanned bool
	slip    bool
}

func newPage(doc doctext.Document) *page {
	p := &page{lines: doc.Lines, scanned: doc.Scanned}
	for _, line := range doc.Lines {
		p.lower = append(p.lower, lower(line.Text))
	}
	p.all = strings.Join(p.lower, "\n")
	p.slip = slipWords.MatchString(p.all) && !invoiceWords.MatchString(p.all)
	return p
}

// lower wandelt in Kleinbuchstaben, ohne die Länge in Bytes zu ändern.
func lower(text string) string {
	return strings.Map(func(char rune) rune {
		if char >= 'A' && char <= 'Z' {
			return char + 32
		}
		switch char {
		case 'Ä':
			return 'ä'
		case 'Ö':
			return 'ö'
		case 'Ü':
			return 'ü'
		}
		return char
	}, text)
}

func (p *page) legible(line, from, to int) bool {
	return !p.scanned || p.lines[line].Confidence(from, to) >= legible
}

var (
	slipWords    = regexp.MustCompile(`\b(bon|kasse|r[üu]ckgeld|kartenzahlung|girocard|terminal|kassenbon|tse|geg\.|bar)\b`)
	invoiceWords = regexp.MustCompile(`\b(rechnungsnummer|rechnungs-? ?nr|rechnung nr|rechnungsdatum|rechnungsbetrag|invoice)\b`)
	foreignMoney = regexp.MustCompile(`\$|£|\b(usd|gbp|chf|sek|dkk|nok|pln|czk)\b`)
	euro         = regexp.MustCompile(`€|\b(eur|euro)\b`)
	creditNote   = regexp.MustCompile(`(?m)^\s*(gutschrift|stornorechnung|rechnungskorrektur|korrekturrechnung|storno zu|credit note)\b`)
)

// Read sucht die Angaben. today begrenzt das Belegdatum nach oben.
func Read(doc doctext.Document, today time.Time) *Result {
	p := newPage(doc)
	r := &Result{ExpenseType: "invoice", VATLines: []VATLine{}, Unsure: []string{}, Hints: []string{}, Scanned: doc.Scanned}
	if p.slip {
		r.ExpenseType = "receipt"
	}
	amounts := p.amounts()
	p.readTotal(r, amounts)
	p.readVAT(r, amounts)
	p.readNumber(r)
	p.readVendorIDs(r)
	p.readPayment(r)
	p.readDates(r, today)
	p.readVendor(r)
	if foreignMoney.MatchString(p.all) && !euro.MatchString(p.all) {
		r.hint(HintForeignCurrency)
		r.unsure("amount")
	}
	if creditNote.MatchString(p.all) {
		r.hint(HintCreditNote)
		r.unsure("amount")
	}
	return r
}
