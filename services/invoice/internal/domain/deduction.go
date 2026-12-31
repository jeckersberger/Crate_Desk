package domain

import "github.com/google/uuid"

// DeductionRounding kennzeichnet einen reinen Centausgleich der Steuer ohne eigenen Beleg.
const DeductionRounding = "rounding"

// Besteuerung eines Belegs; Abschlag und Schlussrechnung müssen übereinstimmen.
const (
	TaxRuleRegular       = ""
	TaxRuleSmallBusiness = "small_business"
	TaxRuleReverseCharge = "reverse_charge"
)

// Deduction ist ein Beleg, der von der vollen Leistung abgezogen wird. Gutschriften zu einem
// Abschlag stehen als eigene Zeile mit negativen Beträgen, weil sie den Abzug wieder mindern.
type Deduction struct {
	InvoiceID   *uuid.UUID `json:"invoice_id,omitempty"`
	InvoiceType string     `json:"invoice_type"`
	Number      string     `json:"number"`
	Date        string     `json:"date"`
	TaxRule     string     `json:"tax_rule,omitempty"`
	Groups      []VatGroup `json:"groups"`
}

// Gross ist der abgezogene Bruttobetrag.
func (d Deduction) Gross() int64 {
	sum := int64(0)
	for _, group := range d.Groups {
		sum += group.Net + group.Vat
	}
	return sum
}

// Negated kehrt alle Beträge um: für Gutschriften zu Abschlägen und für Stornos.
func (d Deduction) Negated() Deduction {
	groups := make([]VatGroup, len(d.Groups))
	for i, group := range d.Groups {
		groups[i] = VatGroup{Rate: group.Rate, Net: -group.Net, Vat: -group.Vat}
	}
	d.Groups = groups
	return d
}

// DeductionOf übernimmt einen abgeschlossenen Beleg mit seinen festgeschriebenen Beträgen.
func DeductionOf(inv *Invoice, items []*InvoiceItem) Deduction {
	id := inv.ID
	return Deduction{InvoiceID: &id, InvoiceType: inv.InvoiceType, Number: inv.InvoiceNumber, Date: inv.InvoiceDate, TaxRule: inv.TaxRule(), Groups: InvoiceVatGroups(inv, items)}
}

// Advance ist ein Abschlag, der noch in keiner Schlussrechnung abgezogen ist.
type Advance struct {
	Deduction
	Open     int64 `json:"open"`     // noch nicht bezahlt
	Credited int64 `json:"credited"` // bereits gutgeschrieben, mindert den Abzug
	// Own meldet, dass der Abschlag zu diesem Auftrag gehört und nicht nur zum selben Projekt.
	Own bool `json:"own"`
}

// TaxFree meldet, dass der Beleg keine Umsatzsteuer ausweist.
func (i *Invoice) TaxFree() bool { return i.Kleinunternehmer || i.IsReverseCharge }

// TaxRule nennt die Besteuerung des Belegs.
func (i *Invoice) TaxRule() string {
	switch {
	case i.Kleinunternehmer:
		return TaxRuleSmallBusiness
	case i.IsReverseCharge:
		return TaxRuleReverseCharge
	}
	return TaxRuleRegular
}

// Listed sind die abgezogenen Belege ohne den Centausgleich.
func (i *Invoice) Listed() []Deduction {
	var listed []Deduction
	for _, deduction := range i.Deductions {
		if deduction.InvoiceType != DeductionRounding {
			listed = append(listed, deduction)
		}
	}
	return listed
}
