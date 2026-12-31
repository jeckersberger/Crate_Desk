package receipt

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	legalForm   = regexp.MustCompile(`(?i)\b(gmbh|ag|kg|kgaa|ohg|ug|gbr|e\. ?k\.|e\. ?v\.|se|mbh|ltd|limited|inc|llc|b\.v\.|s\.a\.|s\.r\.l|plc|eg)(?:\b|\.|$)`)
	postalTown  = regexp.MustCompile(`\b\d{4,5} [A-ZÄÖÜ][a-zäöüß]`)
	partsOf     = regexp.MustCompile(` [·•|“”–—:-] |[·•|]|, |\s{2,}`)
	recipient   = regexp.MustCompile(`^\s*(an|bill to|rechnung an|sold to|ship to|kunde|lieferadresse|lieferanschrift|rechnungsadresse|rechnungsanschrift|empfänger|firma|herrn?|frau):?\s*$`)
	footerWords = regexp.MustCompile(`\bust\b|ust-?id|umsatzsteuer|hrb|hra\b|amtsgericht|geschäftsführ|vorstand|iban|steuernummer|steuer-nr|st\.-nr|registergericht|kontoinhaber|gläubiger`)
	notName     = regexp.MustCompile(`^(rechnung|beleg|quittung|kassen|gutschrift|lieferschein|datum|kunden|telefon|www|http|herzlich|sehr geehrte|bewirtung|umsatzsteuer)|^(invoice|date|due|total|amount|summe|original|kopie|seite|page|tel|receipt|willkommen|vielen dank|ihre?|an)\b`)
)

// readVendor wählt den Namen, für den am meisten spricht: Absenderzeile,
// Fußzeile mit Firmenangaben, erste Zeile, Rechtsform.
func (p *page) readVendor(r *Result) {
	scores, names, order := map[string]int{}, map[string]string{}, []string{}
	places := map[string][3]int{}
	add := func(name string, line, points int) {
		name = tidyName(name)
		key := nameKey(name)
		if len(key) < 3 || notName.MatchString(strings.ToLower(name)) || !strings.ContainsFunc(name, unicode.IsLetter) {
			return
		}
		if _, known := scores[key]; !known {
			// „Stadtwerke Musterstadt“ und „Stadtwerke Musterstadt GmbH“ sind dieselbe Firma.
			for _, other := range order {
				if strings.HasPrefix(key, other) || strings.HasPrefix(other, key) {
					if len(key) > len(other) {
						names[other] = name
					}
					scores[other] += points + 1
					return
				}
			}
			order = append(order, key)
			names[key] = name
			start := strings.Index(p.lines[line].Text, name)
			places[key] = [3]int{line, max(start, 0), max(start, 0) + len(name)}
		} else {
			points++ // Der Name steht mehrmals auf dem Beleg.
		}
		scores[key] += points
	}
	first := true
	for i, line := range p.lines {
		parts := partsOf.Split(strings.TrimSpace(line.Text), -1)
		skip := i > 0 && recipient.MatchString(p.lower[i-1])
		low := strings.ToLower(tidyName(parts[0]))
		if first && !skip && countLetters(parts[0]) >= 3 && !notName.MatchString(low) && !recipient.MatchString(low) {
			first = false
			if p.slip {
				add(parts[0], i, 3)
			} else {
				add(parts[0], i, 2)
			}
		}
		if skip {
			continue
		}
		switch {
		case len(parts) > 2 && postalTown.MatchString(line.Text) && countLetters(parts[0]) >= 3 && i < 12:
			add(parts[0], i, 4)
		case footerWords.MatchString(p.lower[i]) && legalForm.MatchString(line.Text):
			for _, part := range parts {
				if legalForm.MatchString(part) && !footerWords.MatchString(strings.ToLower(part)) {
					add(part, i, 4)
					break
				}
			}
		case legalForm.MatchString(line.Text):
			for _, part := range parts {
				if legalForm.MatchString(part) && countLetters(part) <= 60 {
					add(part, i, 1)
					break
				}
			}
		}
	}
	best := ""
	for _, key := range order {
		if best == "" || scores[key] > scores[best] {
			best = key
		}
	}
	if best == "" {
		r.unsure("vendor")
		return
	}
	r.Vendor = names[best]
	place := places[best]
	if scores[best] < 6 || !p.legible(place[0], place[1], place[2]) {
		r.unsure("vendor")
	}
}

func tidyName(name string) string {
	name = strings.TrimFunc(name, func(char rune) bool {
		return !unicode.IsLetter(char) && !unicode.IsDigit(char) && char != ')' && char != '.' && char != '&'
	})
	name = strings.TrimPrefix(name, ".")
	if runes := []rune(name); len(runes) > 120 {
		name = string(runes[:120])
	}
	return strings.Join(strings.Fields(name), " ")
}

func nameKey(name string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			return unicode.ToLower(char)
		}
		return -1
	}, name)
}

func countLetters(text string) int {
	count := 0
	for _, char := range text {
		if unicode.IsLetter(char) {
			count++
		}
	}
	return count
}

var paymentWords = []struct {
	method  string
	pattern *regexp.Regexp
}{
	{"direct_debit", regexp.MustCompile(`lastschrift|abgebucht|eingezogen|direct debit`)},
	{"paypal", regexp.MustCompile(`paypal`)},
	{"card", regexp.MustCompile(`kartenzahlung|girocard|ec-karte|ec-cash|\bvisa\b|mastercard|maestro|kreditkarte|kontaktlos|apple pay|google pay|credit card|american express`)},
	{"cash", regexp.MustCompile(`\bbar\b|barzahlung|bargeld|r[üu]ckgeld`)},
	{"bank_transfer", regexp.MustCompile(`überweis|bank transfer`)},
}

func (p *page) readPayment(r *Result) {
	var found []string
	for _, words := range paymentWords {
		if words.pattern.MatchString(p.all) {
			found = append(found, words.method)
		}
	}
	switch {
	case len(found) == 1:
		r.PaymentMethod = found[0]
	case len(found) == 0 && r.VendorIBAN != "":
		r.PaymentMethod = "bank_transfer"
	case len(found) == 0:
		r.unsure("payment_method")
	case p.slip && strings.Contains(p.all, "ckgeld"):
		r.PaymentMethod = "cash"
	default:
		r.PaymentMethod = found[0]
		if !p.slip && r.VendorIBAN != "" && found[0] != "direct_debit" {
			r.PaymentMethod = "bank_transfer"
		}
		r.unsure("payment_method")
	}
}
