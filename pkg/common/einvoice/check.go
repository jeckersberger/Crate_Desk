package einvoice

import (
	"fmt"
	"math/big"
	"strings"
)

func euro(cents int64) string { return strings.Replace(Decimal(cents), ".", ",", 1) }

// Check rechnet die Summen einer empfangenen Rechnung nach und nennt Abweichungen.
// Das ersetzt keine Prüfung gegen die amtlichen Regeln.
func (d *Document) Check() []string {
	warnings := []string{}
	differ := func(label string, stated, computed int64) {
		if stated != computed {
			warnings = append(warnings, fmt.Sprintf("%s: angegeben %s, nachgerechnet %s.", label, euro(stated), euro(computed)))
		}
	}
	var lines, basis, vat int64
	for _, line := range d.Lines {
		lines += line.Net
	}
	if len(d.Lines) > 0 {
		differ("Summe der Positionen", d.Totals.Lines, lines)
	}
	for _, tax := range d.Taxes {
		basis, vat = basis+tax.Basis, vat+tax.Amount
		expected := new(big.Rat).Mul(big.NewRat(tax.Basis, 1_000_000), big.NewRat(tax.Rate, 1))
		if cents, err := ratCents(expected); err == nil && abs(cents-tax.Amount) > 1 {
			differ(fmt.Sprintf("Steuer zu %s %%", euro(tax.Rate)), tax.Amount, cents)
		}
	}
	if len(d.Taxes) > 0 {
		differ("Nettobetrag", d.Totals.Net, basis)
		differ("Steuerbetrag", d.Totals.Vat, vat)
	}
	differ("Nettobetrag aus Positionen, Rabatten und Zuschlägen", d.Totals.Net, d.Totals.Lines-d.Totals.Allowances+d.Totals.Charges)
	differ("Bruttobetrag", d.Totals.Gross, d.Totals.Net+d.Totals.Vat)
	differ("Zahlbetrag", d.Totals.Payable, d.Totals.Gross-d.Totals.Prepaid+d.Totals.Rounding)
	return warnings
}

func abs(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
