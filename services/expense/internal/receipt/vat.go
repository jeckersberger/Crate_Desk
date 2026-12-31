package receipt

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	percent       = regexp.MustCompile(`(\d{1,2})(?:[.,](\d{1,2}))? ?%`)
	taxFree       = regexp.MustCompile(`kleinunternehmer|keine (umsatzsteuer|mehrwertsteuer|mwst|ust)|19 ?(abs\.? ?1 ?)?(ustg|umsatzsteuergesetz)|(umsatz|mehrwert)?steuerfrei|ohne (ausweis|berechnung) (der|von) (umsatzsteuer|mwst)|nicht umsatzsteuerpflichtig`)
	reverseCharge = regexp.MustCompile(`reverse[ -]charge|steuerschuldnerschaft`)
	notTax        = regexp.MustCompile(`skonto|rabatt|zinsen|nachlass|discount`)
)

func (p *page) readVAT(r *Result, amounts []money) {
	rows := p.vatRows(amounts)
	taxed := slices.DeleteFunc(slices.Clone(rows), func(row vatRow) bool { return row.Rate == 0 })
	rates := map[int]bool{}
	for _, row := range taxed {
		rates[row.Rate] = true
	}
	set := func(rate int) { r.VATRate = &rate }
	if rate, _, ok := proof(r.Amount, amounts); ok && len(rates) < 2 {
		set(rate)
		return
	}
	switch {
	case reverseCharge.MatchString(p.all):
		set(0)
		r.hint(HintReverseCharge)
		r.unsure("vat_rate")
	case len(rates) > 1:
		r.hint(HintMixedVAT)
		r.unsure("vat_rate")
		for _, row := range rows {
			if row.Gross > 0 {
				r.VATLines = append(r.VATLines, row.VATLine)
			}
		}
	case taxFree.MatchString(p.all):
		set(0)
	case len(taxed) > 0:
		set(taxed[0].Rate)
		if !taxed[0].clear || !p.taxPrinted(r.Amount, taxed[0].Rate, amounts) && p.scanned {
			r.unsure("vat_rate")
		}
	default:
		for _, rate := range usualRates {
			if p.taxPrinted(r.Amount, rate, amounts) {
				set(rate)
				break
			}
		}
		r.unsure("vat_rate")
	}
}

// taxPrinted prüft, ob die im Gesamtbetrag enthaltene Steuer auf dem Beleg steht.
func (p *page) taxPrinted(gross int64, rate int, amounts []money) bool {
	return gross > 0 && slices.ContainsFunc(amounts, func(m money) bool {
		return near(m.cents*int64(10000+rate), gross*int64(rate)) || max(m.cents*int64(10000+rate)-gross*int64(rate), gross*int64(rate)-m.cents*int64(10000+rate)) <= int64(10000+rate)
	})
}

type vatRow struct {
	VATLine
	clear bool
}

// vatRows liest die Zeilen, die einen Steuersatz nennen, samt der Beträge daneben.
func (p *page) vatRows(amounts []money) []vatRow {
	var rows []vatRow
	table := -10 // Zeile mit der Überschrift einer Steuertabelle
	for i, text := range p.lower {
		if taxWords.MatchString(text) && strings.Contains(text, "netto") {
			table = i
		}
		if notTax.MatchString(text) || !taxWords.MatchString(text) && i-table > 4 {
			continue
		}
		found := percent.FindAllStringSubmatchIndex(text, -1)
		if len(found) != 1 {
			continue
		}
		at := found[0]
		whole, _ := strconv.Atoi(text[at[2]:at[3]])
		rate := whole * 100
		if at[4] >= 0 {
			part, _ := strconv.Atoi((text[at[4]:at[5]] + "0")[:2])
			rate += part
		}
		if rate > 2700 {
			continue
		}
		row := vatRow{VATLine{Rate: rate}, p.legible(i, at[0], at[1])}
		var here []int64
		for _, amount := range amounts {
			if amount.line == i {
				here = append(here, amount.cents)
			}
		}
		row.Gross, row.VAT = split(here, rate)
		if !slices.ContainsFunc(rows, func(other vatRow) bool { return other.Rate == rate && (row.Gross == 0 || other.Gross == row.Gross) }) {
			rows = append(rows, row)
		}
	}
	return rows
}

// split erkennt unter den Beträgen einer Zeile Netto, Steuer und Brutto.
func split(cents []int64, rate int) (gross, vat int64) {
	for _, net := range cents {
		for _, tax := range cents {
			if tax < net && near(net*int64(rate), tax*10000) && rate > 0 {
				return net + tax, tax
			}
		}
	}
	return 0, 0
}
