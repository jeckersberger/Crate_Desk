package receipt

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// money ist ein Betrag in Cent mit seiner Fundstelle.
type money struct {
	line, start, end int
	cents            int64
}

var (
	commaMoney = regexp.MustCompile(`\d{1,3}(?:[. ]\d{3})+, ?\d{2}|\d+, ?\d{2}`)
	pointMoney = regexp.MustCompile(`\d{1,3}(?:,\d{3})+\.\d{2}|\d+\.\d{2}`)
)

// amounts sammelt alle Beträge in der Schreibweise, die auf dem Beleg überwiegt.
func (p *page) amounts() []money {
	comma, point := p.find(commaMoney), p.find(pointMoney)
	if len(point) > len(comma) {
		return point
	}
	return comma
}

func (p *page) find(pattern *regexp.Regexp) []money {
	var found []money
	for i, line := range p.lines {
		for _, at := range pattern.FindAllStringIndex(line.Text, -1) {
			before, after := line.Text[:at[0]], line.Text[at[1]:]
			if before != "" && strings.ContainsRune("0123456789.,/:-", rune(before[len(before)-1])) && !strings.HasSuffix(before, " -") {
				continue
			}
			if after != "" && (after[0] >= '0' && after[0] <= '9' || len(after) > 1 && strings.ContainsRune(".,/", rune(after[0])) && after[1] >= '0' && after[1] <= '9') {
				continue
			}
			if strings.HasPrefix(strings.TrimLeft(after, " "), "%") {
				continue
			}
			digits := strings.Map(func(char rune) rune {
				if char >= '0' && char <= '9' {
					return char
				}
				return -1
			}, line.Text[at[0]:at[1]])
			if cents, err := strconv.ParseInt(digits, 10, 64); err == nil && cents > 0 && cents < 99_999_999_999 {
				found = append(found, money{i, at[0], at[1], cents})
			}
		}
	}
	return found
}

var (
	strongTotal = regexp.MustCompile(`zahlbetrag|zu zahlen|rechnungsbetrag|rechnungsendbetrag|gesamtbetrag|endbetrag|endsumme|gesamtsumme|rechnungssumme|bruttobetrag|summe brutto|gesamt brutto|gesamtpreis brutto|gesamt inkl|summe inkl|fälliger betrag|amount due|amount paid|grand total|total due`)
	plainTotal  = regexp.MustCompile(`\b(summe|total|gesamt|brutto|zu überweisen)\b`)
	weakTotal   = regexp.MustCompile(`\b(betrag|kartenzahlung|girocard|ec-karte|visa|mastercard|pauschale|pauschal|honorar)\b`)
	notTotal    = regexp.MustCompile(`netto|zwischensumme|subtotal|rabatt|skonto|gegeben|r[üu]ckgeld|übertrag|guthaben|anzahlung|abschlag|einzelpreis|\bbar\b|excl|exkl|ohne mwst|ohne ust`)
	taxWords    = regexp.MustCompile(`mwst|mehrwertsteuer|umsatzsteuer|\bust\b|\bust\.|steuer|\bvat\b|\btax\b`)
	including   = regexp.MustCompile(`inkl|incl|einschl|brutto`)
)

// rank bewertet, wie deutlich eine Zeile den Endbetrag nennt.
func rank(label string) int {
	switch {
	case notTotal.MatchString(label) && !strings.Contains(label, "brutto"):
		return 0
	case taxWords.MatchString(label) && !including.MatchString(label):
		return 0
	case strongTotal.MatchString(label):
		return 3
	case plainTotal.MatchString(label):
		return 2
	case weakTotal.MatchString(label):
		return 1
	}
	return 0
}

type total struct {
	money
	rank int
}

func (p *page) readTotal(r *Result, amounts []money) {
	totals := p.labelledTotals(amounts)
	labelled := len(totals) > 0
	if !labelled {
		for _, amount := range amounts {
			if !notTotal.MatchString(p.lower[amount.line]) {
				totals = append(totals, total{amount, 0})
			}
		}
	}
	if len(totals) == 0 {
		r.unsure("amount")
		return
	}
	proven := func(t total) bool { _, _, ok := proof(t.cents, amounts); return ok }
	slices.SortStableFunc(totals, func(a, b total) int {
		if a.rank != b.rank {
			return b.rank - a.rank
		}
		if x, y := proven(a), proven(b); x != y {
			if x {
				return -1
			}
			return 1
		}
		return int(max(min(b.cents-a.cents, 1), -1))
	})
	best := totals[0]
	// Ein rechnerisch bestätigter Betrag schlägt eine bessere Beschriftung.
	if !proven(best) {
		if i := slices.IndexFunc(totals, proven); i >= 0 && totals[i].rank > 0 && totals[i].cents > best.cents {
			best = totals[i]
		}
	}
	r.Amount = best.cents
	same, others := 0, false
	for _, amount := range amounts {
		if amount.cents == best.cents {
			same++
		}
	}
	for _, t := range totals {
		others = others || t.rank == best.rank && t.cents != best.cents
	}
	clear := p.legible(best.line, best.start, best.end)
	only := same == len(amounts) // Es gibt keinen anderen Betrag, der gemeint sein könnte.
	switch {
	case only && clear && labelled:
	case !labelled || others && !proven(best):
		r.unsure("amount")
	case proven(best) && (clear || same > 1):
	case p.scanned && (!clear || same < 2):
		r.unsure("amount")
	case best.rank < 2:
		r.unsure("amount")
	}
}

func (p *page) labelledTotals(amounts []money) []total {
	var totals []total
	byLine := map[int][]money{}
	for _, amount := range amounts {
		byLine[amount.line] = append(byLine[amount.line], amount)
	}
	for i, text := range p.lower {
		here := byLine[i]
		if len(here) > 0 {
			last := here[len(here)-1]
			if score := rank(text[:here[0].start]); score > 0 {
				totals = append(totals, total{last, score})
			}
			continue
		}
		// Überschrift über dem Betrag, etwa in einer Tabelle „Netto | MwSt | Brutto“.
		for _, at := range slices.Concat(strongTotal.FindAllStringIndex(text, -1), plainTotal.FindAllStringIndex(text, -1)) {
			if below, ok := p.below(i, at[0], at[1], byLine); ok && !strings.Contains(text[at[0]:at[1]], "netto") {
				totals = append(totals, total{below, 2})
			}
		}
	}
	return totals
}

// below liefert den Betrag unter einer Überschrift, sofern dort nur eine Zeile mit Beträgen steht.
func (p *page) below(line, start, end int, byLine map[int][]money) (money, bool) {
	from, to := p.columns(line, start, end)
	for next := line + 1; next <= line+2 && next < len(p.lines); next++ {
		if len(byLine[next]) == 0 {
			continue
		}
		if len(byLine[next+1]) == len(byLine[next]) && len(byLine[next]) > 1 {
			return money{}, false // mehrere Zeilen: Der Betrag ist nur ein Teil.
		}
		for _, amount := range byLine[next] {
			if a, b := p.columns(next, amount.start, amount.end); a <= to+2 && b >= from-2 {
				return amount, true
			}
		}
		return money{}, false
	}
	return money{}, false
}

// columns rechnet Bytes in Spalten um; Umlaute zählen nur einmal.
func (p *page) columns(line, start, end int) (int, int) {
	text := p.lines[line].Text
	return len([]rune(text[:start])), len([]rune(text[:end]))
}

// usualRates sind die deutschen Steuersätze in Hundertstel Prozent.
var usualRates = []int{1900, 700}

// proof sucht Netto und Steuer, die zusammen genau den Betrag ergeben.
func proof(gross int64, amounts []money) (rate int, vat int64, ok bool) {
	for _, tax := range amounts {
		net := gross - tax.cents
		if net <= tax.cents || !slices.ContainsFunc(amounts, func(m money) bool { return m.cents == net }) {
			continue
		}
		for _, rate := range []int{1900, 700, 2000, 1000, 1300, 810, 2100, 1600, 500} {
			if near(net*int64(rate), tax.cents*10000) {
				return rate, tax.cents, true
			}
		}
	}
	return 0, 0, false
}

// near vergleicht mit zwei Cent Spielraum für Rundungen je Position.
func near(a, b int64) bool { return max(a-b, b-a) <= 2*10000 }
