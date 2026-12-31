package domain

import "sort"

// BasisPoints ist die Einheit aller Prozentwerte (10000 = 100 %).
const BasisPoints int64 = 10000

// Line ist der für die Steuerberechnung nötige Teil einer Position.
type Line struct {
	Quantity    Quantity
	UnitPrice   int64
	DiscountPct int64
	VatRate     int64
}

// VatGroup fasst Netto und Steuer eines Steuersatzes zusammen.
type VatGroup struct {
	Rate int64 `json:"rate"`
	Net  int64 `json:"net"`
	Vat  int64 `json:"vat"`
}

// Totals ist das Ergebnis der Rechnungsberechnung in Cent.
type Totals struct {
	Net    int64
	Vat    int64
	Gross  int64
	Groups []VatGroup
}

// roundDiv teilt kaufmännisch gerundet (Hälfte vom Nullpunkt weg), damit
// Stornobeträge exakt der negierte Ursprungsbetrag sind.
func roundDiv(value, divisor int64) int64 {
	if value < 0 {
		return -((-value + divisor/2) / divisor)
	}
	return (value + divisor/2) / divisor
}

// LineNet berechnet den Nettobetrag einer Position nach Positionsrabatt; je
// Position wird genau einmal gerundet.
func (l Line) LineNet() int64 {
	return l.Quantity.times(l.UnitPrice, BasisPoints-l.DiscountPct)
}

// CalculateTotals rechnet je Steuersatz: Positionen summieren, Gesamtrabatt
// abziehen, Steuer runden. taxFree gilt für Kleinunternehmer und Reverse Charge.
func CalculateTotals(lines []Line, discountPct int64, taxFree bool) Totals {
	nets := map[int64]int64{}
	for _, line := range lines {
		rate := line.VatRate
		if taxFree {
			rate = 0
		}
		nets[rate] += line.LineNet()
	}
	groups := make(map[int64]VatGroup, len(nets))
	for rate, net := range nets {
		net = roundDiv(net*(BasisPoints-discountPct), BasisPoints)
		groups[rate] = VatGroup{Rate: rate, Net: net, Vat: roundDiv(net*rate, BasisPoints)}
	}
	return sumGroups(groups)
}

// SortedGroups ordnet Steuergruppen nach absteigendem Satz.
func SortedGroups(groups map[int64]VatGroup) []VatGroup { return sumGroups(groups).Groups }

func sumGroups(groups map[int64]VatGroup) Totals {
	totals := Totals{Groups: make([]VatGroup, 0, len(groups))}
	for _, group := range groups {
		totals.Groups = append(totals.Groups, group)
		totals.Net += group.Net
		totals.Vat += group.Vat
	}
	sort.Slice(totals.Groups, func(i, j int) bool { return totals.Groups[i].Rate > totals.Groups[j].Rate })
	totals.Gross = totals.Net + totals.Vat
	return totals
}

// InvoiceTotals berechnet den Rechnungsbetrag: volle Leistung abzüglich der Abschläge. Netto und
// Steuer werden je Satz centgenau abgezogen, nicht neu gerundet. So ergeben alle Belege eines
// Auftrags zusammen genau die volle Leistung.
func InvoiceTotals(inv *Invoice, items []*InvoiceItem) Totals {
	totals := ServiceTotals(inv, items)
	if len(inv.Deductions) == 0 {
		return totals
	}
	groups := map[int64]VatGroup{}
	for _, group := range totals.Groups {
		groups[group.Rate] = group
	}
	for _, deduction := range inv.Deductions {
		for _, group := range deduction.Groups {
			rest := groups[group.Rate]
			groups[group.Rate] = VatGroup{Rate: group.Rate, Net: rest.Net - group.Net, Vat: rest.Vat - group.Vat}
		}
	}
	return sumGroups(groups)
}

// ServiceTotals berechnet die volle Leistung aus den Positionen, ohne Abzüge.
func ServiceTotals(inv *Invoice, items []*InvoiceItem) Totals {
	lines := make([]Line, len(items))
	for i, item := range items {
		lines[i] = Line{item.Quantity, item.UnitPrice, item.DiscountPct, item.VatRate}
	}
	return CalculateTotals(lines, inv.DiscountPct, inv.TaxFree())
}

// InvoiceVatGroups liefert die Steuergruppen passend zu den gespeicherten
// Summen. Altbestände wurden abgeschnitten statt gerundet; dort gelten die
// festgeschriebenen Beträge.
func InvoiceVatGroups(inv *Invoice, items []*InvoiceItem) []VatGroup {
	totals := InvoiceTotals(inv, items)
	if totals.Net == inv.TotalNet && totals.Vat == inv.TotalVat {
		return totals.Groups
	}
	rate := inv.VatRate
	if inv.TaxFree() {
		rate = 0
	}
	return []VatGroup{{Rate: rate, Net: inv.TotalNet, Vat: inv.TotalVat}}
}

// QuoteTotals berechnet ein Angebot aus seinen Positionen.
func QuoteTotals(quote *Quote, items []*QuoteItem) Totals {
	lines := make([]Line, len(items))
	for i, item := range items {
		lines[i] = Line{item.Quantity, item.UnitPrice, item.DiscountPct, item.VatRate}
	}
	return CalculateTotals(lines, quote.DiscountPct, quote.Kleinunternehmer)
}
