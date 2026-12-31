package receipt

import (
	"regexp"
	"strings"
	"unicode"
)

// numberLabels sind nach Aussagekraft geordnet.
var numberLabels = []*regexp.Regexp{
	regexp.MustCompile(`rechnungs?[- ]{0,2}(?:nummer|nr|no)\b\.?|\b(?:re|rg)[.-]{0,2} ?nr\b\.?|invoice ?(?:number|no|nr|#)\.?`),
	regexp.MustCompile(`beleg[- ]{0,2}(?:nummer|nr)\b\.?|quittungs?[- ]{0,2}(?:nummer|nr)\b\.?|receipt ?(?:number|no|#)\.?`),
	regexp.MustCompile(`\bbon[- ]{0,2}(?:nummer|nr)?\b\.?`),
	regexp.MustCompile(`^\s*rechnung\b`),
}

var numberValue = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9/_.\-]*`)

func (p *page) readNumber(r *Result) {
	for _, label := range numberLabels {
		for i, text := range p.lower {
			for _, at := range label.FindAllStringIndex(text, -1) {
				line, start, end, ok := p.valueOf(i, at[0], at[1])
				if !ok {
					continue
				}
				r.ReceiptNumber = p.lines[line].Text[start:end]
				if !p.legible(line, start, end) {
					r.unsure("receipt_number")
				}
				return
			}
		}
	}
	if !p.slip {
		r.unsure("receipt_number")
	}
}

// valueOf sucht die Nummer rechts neben der Beschriftung, sonst darunter.
func (p *page) valueOf(line, start, end int) (int, int, int, bool) {
	text := p.lines[line].Text
	rest := strings.TrimLeft(text[end:], " :#.")
	if at := numberValue.FindStringIndex(rest); at != nil && at[0] == 0 {
		offset := len(text) - len(rest)
		if value := strings.TrimRight(rest[:at[1]], ".-/"); isNumber(value) {
			return line, offset, offset + len(value), true
		}
	}
	if line+1 >= len(p.lines) {
		return 0, 0, 0, false
	}
	from, to := p.columns(line, start, end)
	for _, at := range numberValue.FindAllStringIndex(p.lines[line+1].Text, -1) {
		if a, b := p.columns(line+1, at[0], at[1]); a <= to && b >= from && isNumber(p.lines[line+1].Text[at[0]:at[1]]) {
			return line + 1, at[0], at[1], true
		}
	}
	return 0, 0, 0, false
}

func isNumber(value string) bool {
	if len(value) > 40 || !strings.ContainsAny(value, "0123456789") || dottedDate.MatchString(value) || isoDate.FindString(value) == value {
		return false
	}
	return true
}

var (
	ownParty   = regexp.MustCompile(`(ihr|ihre|ihrer|ihrem|ihren|your) (konto|iban|ust|vat|umsatzsteuer|bank)`)
	vatIDStart = regexp.MustCompile(`DE ?(\d{3}) ?(\d{3}) ?(\d{3})|ATU ?(\d{8})|\b((?:BE|BG|CY|CZ|DK|EE|EL|ES|FI|FR|HR|HU|IE|IT|LT|LU|LV|MT|NL|PL|PT|RO|SE|SI|SK) ?[0-9A-Z]{8,12})\b`)
	vatIDLabel = regexp.MustCompile(`ust[.-]{0,2} ?-?id|umsatzsteuer-?id|\buid\b|vat (?:id|no|number|reg)`)
)

func (p *page) readVendorIDs(r *Result) {
	ibans, ids, labelled, clear := []string{}, []string{}, [2]bool{}, true
	for i, line := range p.lines {
		if ownParty.MatchString(p.lower[i]) {
			continue
		}
		labelled[0] = labelled[0] || strings.Contains(p.lower[i], "iban")
		labelled[1] = labelled[1] || vatIDLabel.MatchString(p.lower[i])
		ibans = addNew(ibans, findIBANs(line.Text)...)
		for _, at := range vatIDStart.FindAllStringSubmatchIndex(line.Text, -1) {
			value := strings.ReplaceAll(line.Text[at[0]:at[1]], " ", "")
			after := line.Text[at[1]:]
			if after != "" && after[0] >= '0' && after[0] <= '9' {
				continue
			}
			if strings.HasPrefix(value, "DE") && !validGermanVATID(value) || at[10] >= 0 && !vatIDLabel.MatchString(p.lower[i][:at[0]]) {
				continue
			}
			ids = addNew(ids, value)
			clear = clear && p.legible(i, at[0], at[1])
		}
	}
	if len(ibans) > 0 {
		r.VendorIBAN = ibans[0]
	}
	if len(ids) > 0 {
		r.VendorVATID = ids[0]
	}
	// Eine unleserliche oder mehrdeutige Angabe soll auffallen, eine fehlende nicht.
	if len(ibans) > 1 || len(ibans) == 0 && labelled[0] {
		r.unsure("vendor_iban")
	}
	if len(ids) > 1 || !clear || len(ids) == 0 && labelled[1] {
		r.unsure("vendor_vat_id")
	}
}

func addNew(list []string, values ...string) []string {
	for _, value := range values {
		known := false
		for _, other := range list {
			known = known || other == value
		}
		if !known {
			list = append(list, value)
		}
	}
	return list
}

var ibanLength = map[string]int{"DE": 22, "AT": 20, "CH": 21, "LI": 21, "NL": 18, "BE": 16, "FR": 27, "IT": 27, "ES": 24, "LU": 20, "DK": 18, "PL": 28, "CZ": 24, "SE": 24, "IE": 22, "GB": 22, "LT": 20, "FI": 18, "PT": 25, "EE": 20, "LV": 21, "SK": 24, "SI": 19, "HU": 28, "HR": 21, "RO": 24, "BG": 22}

// digitLooks sind Buchstaben, die die Texterkennung gern mit Ziffern verwechselt.
var digitLooks = strings.NewReplacer("O", "0", "I", "1", "L", "1", "S", "5", "B", "8", "Z", "2")

// findIBANs liefert nur Nummern mit richtiger Prüfziffer; damit sind auch
// berichtigte Lesefehler zuverlässig.
func findIBANs(text string) []string {
	var found []string
	for i := 0; i+2 < len(text); i++ {
		length := ibanLength[text[i:i+2]]
		if length == 0 || i > 0 && unicode.IsLetter(rune(text[i-1])) {
			continue
		}
		var value strings.Builder
		for _, char := range text[i:] {
			if value.Len() == length || char != ' ' && !(char >= '0' && char <= '9' || char >= 'A' && char <= 'Z') {
				break
			}
			if char != ' ' {
				value.WriteRune(char)
			}
		}
		if value.Len() != length {
			continue
		}
		iban := value.String()
		if iban[:2] == "DE" || iban[:2] == "AT" {
			iban = iban[:2] + digitLooks.Replace(iban[2:])
		}
		if validIBAN(iban) {
			found = append(found, iban)
		}
	}
	return found
}

func validIBAN(iban string) bool {
	rest := 0
	for _, char := range iban[4:] + iban[:4] {
		if char >= 'A' {
			rest = (rest*100 + int(char-'A') + 10) % 97
		} else {
			rest = (rest*10 + int(char-'0')) % 97
		}
	}
	return rest == 1
}

// validGermanVATID prüft die letzte Ziffer nach ISO 7064 (Mod 11, 10).
func validGermanVATID(id string) bool {
	product := 10
	for _, char := range id[2:10] {
		sum := (int(char-'0') + product) % 10
		if sum == 0 {
			sum = 10
		}
		product = 2 * sum % 11
	}
	return (11-product)%10 == int(id[10]-'0')
}
