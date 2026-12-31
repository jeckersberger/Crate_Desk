package application

import (
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// PDF-Auszüge haben keinen festen Aufbau. Deshalb werden die üblichen Muster
// deutscher Banken gelesen und das Ergebnis nachgerechnet: Nur wenn alter
// Kontostand plus alle Buchungen den neuen Kontostand ergibt, wird es verwendet.

const (
	pdfDate   = `\d{2}\.\d{2}\.(?:\d{4}|\d{2})?`
	pdfAmount = `([+\-]\s{0,2})?(\d{1,3}(?:\.\d{3})+|\d+),(\d{2})\s{0,3}([+\-SH])?\s?(?:€|EUR|Euro)?`
)

var (
	pdfStart     = regexp.MustCompile(`^(\s*)(` + pdfDate + `)(?:\s+(` + pdfDate + `))?(?:\s+|$)`)
	pdfTail      = regexp.MustCompile(`(?:^|\s)` + pdfAmount + `\s*$`)
	pdfGroup     = regexp.MustCompile(`(?i)^\s*Buchungsdatum:?\s+(` + pdfDate + `)\s*$`)
	pdfShortDate = regexp.MustCompile(`\s\d{2}\.\d{2}\.?(?:\d{4}|\d{2})?\s*$`)
	pdfYears     = regexp.MustCompile(`^\s*(?:20\d{2}\s+){1,2}`)
	pdfFullDate  = regexp.MustCompile(`\b\d{2}\.\d{2}\.\d{4}\b`)
	pdfOpening   = regexp.MustCompile(`(?i)(alte[rn]?\s+(konto(stand)?|saldo)|anfangs(saldo|bestand|kontostand)|saldovortrag|startsaldo|(letzter|vorheriger)\s+kontostand|opening balance)`)
	pdfClosing   = regexp.MustCompile(`(?i)(neue[rn]?\s+(kontostand|saldo)|(end|schluss|abschluss)(saldo|bestand|kontostand)|closing balance)`)
	pdfBalance   = regexp.MustCompile(`(?i)\b(kontostand|saldo)\s+(am|per|zum|vom)\b`)
	pdfIgnored   = regexp.MustCompile(`(?i)(übertrag|zwischensumme|zwischensaldo|\bsumme\b|gesamtumsatz|gesamtsumme|dispo|kreditlinie|überziehung|kreditrahmen)`)
	pdfIBAN      = regexp.MustCompile(`\b[A-Z]{2}\d{2}(?:\s?[0-9A-Z]{4}){3,7}(?:\s?[0-9A-Z]{1,3})?\b`)
	pdfGerman    = regexp.MustCompile(`\bDE\d{2}(?:\s?\d{4}){4}\s?\d{2}\b`)
	pdfColumns   = regexp.MustCompile(`(?i)(soll|belastung(?:en)?|lastschrift(?:en)?|lasten|ausgang)\b.*\b(haben|gutschrift(?:en)?|gunsten|eingang)\b`)
	pdfKind      = regexp.MustCompile(`(?i)^((sepa|online|echtzeit|eil|euro|von|an)\b[-\s]*|\S*(überweisung|überw|gutschr|lastschr|dauerauftr|auftrag|zahlung|entgelt|abschluss|einzug|einzahlung)[^\s]*[\s,:/-]*)+`)
)

// pdfValue ist ein Betrag am Zeilenende; sign ist 0, wenn kein Vorzeichen dabeisteht.
type pdfValue struct {
	cents int64
	sign  int64
	end   int // Spalte hinter der letzten Ziffer
}

type pdfRow struct {
	date, value string
	amounts     []pdfValue // von rechts nach links
	soll, haben int        // Spaltenenden der Überschriften, 0 = unbekannt
	kind        string
	text        []string
	line        int
}

func columnOf(line string, bytes int) int { return len([]rune(line[:bytes])) }

// tailAmounts trennt die Beträge am Zeilenende ab; mehrere stehen durch eine Lücke getrennt.
func tailAmounts(line string) (string, []pdfValue) {
	var values []pdfValue
	for {
		at := pdfTail.FindStringSubmatchIndex(line)
		if at == nil || len(values) > 0 && len(line)-len(strings.TrimRight(line, " ")) < 2 {
			return line, values
		}
		part := func(group int) string {
			if at[2*group] < 0 {
				return ""
			}
			return line[at[2*group]:at[2*group+1]]
		}
		cents, err := parseGermanAmount(part(2) + "," + part(3))
		if err != nil {
			return line, values
		}
		value := pdfValue{cents: cents, end: columnOf(line, at[7])}
		switch mark := strings.TrimSpace(part(1)) + part(4); {
		case strings.ContainsAny(mark, "-S"):
			value.sign = -1
		case strings.ContainsAny(mark, "+H"):
			value.sign = 1
		}
		values = append(values, value)
		line = line[:at[0]]
		if at[0] < len(line)+1 && !strings.HasSuffix(line, " ") {
			line += " "
		}
	}
}

type pdfStatement struct {
	rows             []*pdfRow
	opening, closing []pdfPoint
	other            []pdfPoint
	latest           string
}

type pdfPoint struct {
	cents int64
	line  int
	date  string
}

func readPDFLines(text string) *pdfStatement {
	// Die Bank kann andere Striche und Leerzeichen setzen.
	text = strings.NewReplacer("\r", "", "−", "-", "–", "-", "\u00a0", " ", "\t", "    ").Replace(text)
	s, group, soll, haben, blank, number := &pdfStatement{}, "", 0, 0, 0, 0
	var current *pdfRow
	column := 0
	for page, content := range strings.Split(text, "\f") {
		if page > 0 && current != nil && len(current.amounts) > 0 {
			current = nil // Fuß- und Kopfzeilen gehören nicht zur letzten Buchung
		}
		for _, line := range strings.Split(content, "\n") {
			number++
			if strings.TrimSpace(line) == "" {
				if blank++; blank >= 2 && current != nil && len(current.amounts) > 0 {
					current = nil
				}
				continue
			}
			blank = 0
			rest, amounts := tailAmounts(line)
			if point, kind := balanceLine(line, amounts); kind != 0 {
				if point != nil {
					point.line = number
					switch kind {
					case 'o':
						s.opening = append(s.opening, *point)
					case 'c':
						s.closing = append(s.closing, *point)
					default:
						s.other = append(s.other, *point)
					}
				}
				current = nil
				continue
			}
			if len(amounts) == 0 {
				if at := pdfColumns.FindStringSubmatchIndex(line); at != nil && pdfStart.FindString(line) == "" {
					soll, haben, current = columnOf(line, at[3]), columnOf(line, at[5]), nil
					continue
				}
				if found := pdfGroup.FindStringSubmatch(line); found != nil {
					group, current = found[1], nil
					continue
				}
			}
			start := pdfStart.FindStringSubmatchIndex(rest)
			switch {
			case start != nil && !(len(amounts) == 0 && current != nil && current.value == "" && start[6] < 0 && len(current.text) == 0 && len(current.amounts) > 0):
				current = &pdfRow{date: rest[start[4]:start[5]], amounts: amounts, soll: soll, haben: haben, line: number}
				if start[6] >= 0 {
					current.value = rest[start[6]:start[7]]
				}
				column = columnOf(rest, start[1])
				current.kind = tidy(rest[start[1]:])
				s.rows = append(s.rows, current)
			case start != nil: // ING: zweite Zeile mit Valuta und Verwendungszweck
				current.value = rest[start[4]:start[5]]
				current.text = append(current.text, tidy(rest[start[1]:]))
			case pdfIgnored.MatchString(line):
			case group != "" && len(amounts) > 0:
				current = &pdfRow{date: group, amounts: amounts, soll: soll, haben: haben, line: number, kind: tidy(pdfShortDate.ReplaceAllString(strings.TrimRight(rest, " "), ""))}
				column = 0
				s.rows = append(s.rows, current)
			case current != nil:
				if len(current.amounts) == 0 && len(amounts) > 0 {
					current.amounts, current.soll, current.haben = amounts, soll, haben
				} else {
					rest = line
				}
				body := pdfYears.ReplaceAllString(rest, "")
				if indent := columnOf(line, len(line)-len(strings.TrimLeft(line, " "))); indent+3 < column && body == rest {
					if len(current.amounts) > 0 {
						current = nil
					}
					continue
				}
				if value := tidy(body); value != "" && len(current.text) < 15 {
					current.text = append(current.text, value)
				}
			}
		}
	}
	for _, point := range append(append(append([]pdfPoint{}, s.closing...), s.other...), s.opening...) {
		s.latest = max(s.latest, point.date)
	}
	if s.latest == "" {
		for _, date := range pdfFullDate.FindAllString(text, -1) {
			if day := parseGermanDate(date); day <= Today() {
				s.latest = max(s.latest, day)
			}
		}
	}
	if len(s.opening) == 0 && len(s.other) > 1 { // „Kontostand am …“ ohne alt und neu
		s.opening = s.other[:1]
	}
	if len(s.closing) == 0 && len(s.other) > 0 {
		s.closing = s.other[len(s.other)-1:]
	}
	return s
}

// balanceLine erkennt Kontostände: o alt, c neu, b ohne Angabe, 0 keine Kontostandszeile.
func balanceLine(line string, amounts []pdfValue) (*pdfPoint, byte) {
	kind := byte(0)
	switch {
	case pdfIgnored.MatchString(line):
		return nil, 0
	case pdfOpening.MatchString(line):
		kind = 'o'
	case pdfClosing.MatchString(line):
		kind = 'c'
	case pdfBalance.MatchString(line):
		kind = 'b'
	}
	if kind == 0 || len(amounts) == 0 {
		return nil, kind
	}
	point := &pdfPoint{cents: amounts[0].cents}
	if amounts[0].sign < 0 {
		point.cents = -point.cents
	}
	if dates := pdfFullDate.FindAllString(line, -1); len(dates) > 0 {
		point.date = parseGermanDate(dates[len(dates)-1])
	}
	return point, kind
}

// amount wählt den Betrag der Buchung; hinten kann noch ein laufender Kontostand stehen.
func (r *pdfRow) amount(skip int) int64 {
	value := r.amounts[min(skip, len(r.amounts)-1)]
	if value.sign != 0 {
		return value.sign * value.cents
	}
	if r.soll > 0 && distance(value.end, r.soll) < distance(value.end, r.haben) {
		return -value.cents
	}
	return value.cents
}

func distance(a, b int) int { return max(a-b, b-a) }

func parseBankPDF(text string) ([]*domain.BankTransaction, []SkippedLine, error) {
	if len(strings.Fields(text)) < 10 {
		return nil, nil, badRequest("Die PDF-Datei enthält keinen lesbaren Text, vermutlich ist sie eingescannt. Bitte den Auszug aus dem Onlinebanking herunterladen.")
	}
	s := readPDFLines(text)
	if len(s.opening) == 0 || len(s.closing) == 0 {
		return nil, nil, badRequest("In der PDF-Datei wurden alter und neuer Kontostand nicht gefunden. Ohne sie lässt sich nicht prüfen, ob alles richtig gelesen wurde. Bitte den Auszug als CSV- oder CAMT-Datei herunterladen.")
	}
	opening, closing := s.opening[0], s.closing[len(s.closing)-1]
	missing, found := int64(0), false
	for _, inside := range []bool{false, true} { // true: nur zwischen den beiden Kontoständen
		for skip := range 2 {
			var rows []*pdfRow
			sum := opening.cents
			for _, row := range s.rows {
				if len(row.amounts) == 0 || inside && (row.line < opening.line || row.line > closing.line) {
					continue
				}
				rows = append(rows, row)
				sum += row.amount(skip)
			}
			if len(rows) > 0 && sum == closing.cents {
				return pdfTransactions(rows, skip, s.latest)
			}
			if !found && len(rows) > 0 {
				missing, found = sum-closing.cents, true
			}
		}
	}
	if !found {
		return nil, nil, badRequest("In der PDF-Datei wurde keine Buchung gefunden. Bitte den Auszug als CSV- oder CAMT-Datei herunterladen.")
	}
	return nil, nil, balanceMismatch(missing)
}

func pdfTransactions(rows []*pdfRow, skip int, latest string) ([]*domain.BankTransaction, []SkippedLine, error) {
	transactions, counter := []*domain.BankTransaction{}, bankCounter{}
	for _, row := range rows {
		booking := withYear(row.date, latest, 7)
		if booking == "" {
			return nil, nil, badRequest("In der PDF-Datei ist ein Buchungstag nicht lesbar. Es wurde nichts übernommen.")
		}
		tx := &domain.BankTransaction{BookingDate: booking, ValueDate: withYear(row.value, booking, 60), Amount: row.amount(skip), Currency: "EUR", MatchConfidence: "none", ImportSource: "pdf"}
		all := strings.Join(append([]string{row.kind}, row.text...), " ")
		if iban := pdfGerman.FindString(all); iban != "" {
			tx.CounterpartyIBAN = strings.ReplaceAll(iban, " ", "")
		} else if iban := strings.ReplaceAll(pdfIBAN.FindString(all), " ", ""); validIBAN(iban) {
			tx.CounterpartyIBAN = iban
		}
		// Der Name steht hinter der Art der Buchung oder in der Zeile darunter.
		name := strings.TrimSpace(pdfKind.ReplaceAllString(row.kind, ""))
		if !strings.ContainsFunc(name, unicode.IsLetter) && len(row.text) > 0 {
			name = row.text[0]
		}
		tx.CounterpartyName, tx.Reference = shorten(name, 200), shorten(tidy(all), 1000)
		counter.stamp(tx)
		transactions = append(transactions, tx)
	}
	return transactions, []SkippedLine{}, nil
}

// withYear ergänzt bei „02.05.“ das Jahr so, dass der Tag höchstens days nach dem Bezugstag liegt.
func withYear(value, reference string, days int) string {
	if day := parseGermanDate(value); day != "" {
		return day
	}
	limit, err := time.Parse(isoDate, reference)
	if err != nil || value == "" {
		return ""
	}
	limit = limit.AddDate(0, 0, days)
	for year := limit.Year(); year > limit.Year()-5; year-- { // 29.02. gibt es nicht jedes Jahr
		if t, err := time.Parse("02.01.2006", strings.TrimSuffix(value, ".")+"."+time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006")); err == nil && !t.After(limit) {
			return t.Format(isoDate)
		}
	}
	return ""
}
