package application

import (
	"bytes"
	"encoding/csv"
	stderrors "errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// bankColumns ordnet Überschriften gängiger deutscher Bankexporte den Feldern zu.
var bankColumns = map[string][]string{
	"booking":   {"BUCHUNGSTAG", "BUCHUNGSDATUM", "BUCHUNG", "BOOKINGDATE", "COMPLETEDDATE", "DATUM", "DATE"},
	"value":     {"WERTSTELLUNG", "VALUTADATUM", "VALUTA", "WERTSTELLUNGSDATUM", "VALUEDATE"},
	"amount":    {"BETRAG", "BETRAGEUR", "BETRAG€", "UMSATZ", "UMSATZINEUR", "AMOUNT", "AMOUNTEUR"},
	"currency":  {"WAEHRUNG", "WÄHRUNG", "CURRENCY"},
	"reference": {"VERWENDUNGSZWECK", "BUCHUNGSTEXT", "VORGANGVERWENDUNGSZWECK", "VWZ", "PAYMENTREFERENCE", "DESCRIPTION"},
	"name":      {"AUFTRAGGEBER", "BEGUENSTIGTERZAHLUNGSPFLICHTIGER", "BEGÜNSTIGTERZAHLUNGSPFLICHTIGER", "AUFTRAGGEBERBEGÜNSTIGTER", "NAMEZAHLUNGSBETEILIGTER", "ZAHLUNGSPFLICHTIGER", "ZAHLUNGSPFLICHTIGERR", "AUFTRAGGEBEREMPFÄNGER", "NAME", "EMPFÄNGER", "PARTNERNAME", "PAYEE"},
	"iban":      {"IBAN", "KONTONUMMERIBAN", "IBANZAHLUNGSBETEILIGTER", "PARTNERIBAN", "ACCOUNTNUMBER", "KONTONUMMER", "KONTONR"},
	// Nur bei manchen Banken vorhanden.
	"payee":  {"ZAHLUNGSEMPFÄNGERIN", "ZAHLUNGSEMPFÄNGER"},
	"debit":  {"SOLL", "BELASTUNG"},
	"credit": {"HABEN", "GUTSCHRIFT"},
	"mark":   {"SH", "SOLLHABEN"},
	"status": {"STATUS", "INFO", "STATE"},
}

func mapBankHeader(row []string) map[string]int {
	columns := map[string]int{}
	for field, aliases := range bankColumns {
		for _, alias := range aliases {
			for i, cell := range row {
				if _, taken := columns[field]; !taken && (normalize(cell) == alias || strings.ToUpper(strings.TrimSpace(cell)) == alias) {
					columns[field] = i
				}
			}
		}
	}
	return columns
}

func decodeBankFile(data []byte) (string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(data) {
		return string(data), nil
	}
	decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
	return string(decoded), err
}

type csvRow struct {
	line  int
	cells []string
}

func readBankRows(text string, comma rune) ([]csvRow, error) {
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma, reader.LazyQuotes, reader.TrimLeadingSpace, reader.FieldsPerRecord = comma, true, comma != '\t', -1
	var rows []csvRow
	for {
		cells, err := reader.Read()
		if stderrors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		line, _ := reader.FieldPos(0)
		rows = append(rows, csvRow{line, cells})
	}
}

// findBankTable sucht das Trennzeichen, bei dem eine Kopfzeile mit Tag und
// Betrag zu erkennen ist. Banken stellen ihr oft Kontodaten voran.
func findBankTable(text string) (map[string]int, []csvRow, error) {
	for _, comma := range []rune{';', ',', '\t'} {
		rows, err := readBankRows(text, comma)
		if err != nil {
			continue
		}
		for i, row := range rows {
			found := mapBankHeader(row.cells)
			_, hasDate := found["booking"]
			_, hasAmount := found["amount"]
			_, hasDebit := found["debit"]
			_, hasCredit := found["credit"]
			if hasDate && (hasAmount || hasDebit && hasCredit) {
				return found, rows[i+1:], nil
			}
		}
	}
	rows, err := readBankRows(text, ';')
	if err != nil {
		return nil, nil, badRequest("Die CSV-Datei konnte nicht gelesen werden.")
	}
	if len(rows) > 0 && parseGermanDate(strings.TrimSpace(rows[0].cells[0])) == "" {
		rows = rows[1:] // unbekannte Kopfzeile
	}
	return map[string]int{"booking": 0, "value": 1, "amount": 2, "currency": 3, "reference": 4, "name": 5, "iban": 6}, rows, nil
}

// parseBankCSV liest die Buchungen einer CSV-Datei. Ohne erkennbare Kopfzeile gilt die
// Reihenfolge Buchungstag;Wertstellung;Betrag;Währung;Verwendungszweck;Auftraggeber;IBAN.
func parseBankCSV(data []byte) ([]*domain.BankTransaction, []SkippedLine, error) {
	text, err := decodeBankFile(data)
	if err != nil {
		return nil, nil, badRequest("Die Zeichenkodierung der CSV-Datei ist nicht lesbar.")
	}
	columns, rows, err := findBankTable(text)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, badRequest("Die CSV-Datei enthält keine Buchungen.")
	}
	transactions, skipped, counter := []*domain.BankTransaction{}, []SkippedLine{}, bankCounter{}
	for _, row := range rows {
		cell := func(field string) string {
			if index, ok := columns[field]; ok && index < len(row.cells) {
				return strings.TrimSpace(strings.ReplaceAll(row.cells[index], "\x00", ""))
			}
			return ""
		}
		if strings.TrimSpace(strings.Join(row.cells, "")) == "" {
			continue
		}
		booking := parseGermanDate(cell("booking"))
		if booking == "" {
			skipped = append(skipped, SkippedLine{row.line, "Buchungstag nicht lesbar"})
			continue
		}
		if status := strings.ToUpper(cell("status")); strings.Contains(status, "VORGEMERKT") || strings.Contains(status, "PENDING") {
			skipped = append(skipped, SkippedLine{row.line, "Vorgemerkt, noch nicht gebucht"})
			continue
		}
		amount, err := csvAmount(cell)
		if err != nil {
			skipped = append(skipped, SkippedLine{row.line, "Betrag nicht lesbar"})
			continue
		}
		tx := &domain.BankTransaction{BookingDate: booking, ValueDate: parseGermanDate(cell("value")), Amount: amount,
			Currency: strings.ToUpper(cell("currency")), Reference: cell("reference"), CounterpartyName: cell("name"),
			CounterpartyIBAN: strings.ReplaceAll(cell("iban"), " ", ""), MatchConfidence: "none", ImportSource: "csv"}
		if tx.Currency == "" || tx.Currency == "€" {
			tx.Currency = "EUR"
		}
		if payee := cell("payee"); payee != "" && amount < 0 {
			tx.CounterpartyName = payee
		}
		counter.stamp(tx)
		transactions = append(transactions, tx)
	}
	if len(transactions) == 0 {
		return nil, nil, badRequest("In der CSV-Datei wurde keine lesbare Buchung gefunden. Erwartet werden mindestens die Spalten Buchungstag und Betrag.")
	}
	return transactions, skipped, nil
}

// csvAmount liest den Betrag aus einer Spalte, mit eigenem Soll/Haben-Kennzeichen oder aus zwei Spalten.
func csvAmount(cell func(string) string) (int64, error) {
	if value := cell("amount"); value != "" {
		amount, err := parseGermanAmount(value)
		if mark := strings.ToUpper(cell("mark")); amount > 0 && (mark == "S" || mark == "SOLL") {
			amount = -amount
		}
		return amount, err
	}
	if value := cell("credit"); value != "" {
		return parseGermanAmount(value)
	}
	amount, err := parseGermanAmount(cell("debit"))
	return -max(amount, -amount), err
}

var withTime = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})[ T]\d{2}:\d{2}`)

// parseGermanDate liest TT.MM.JJJJ, TT.MM.JJ oder JJJJ-MM-TT, auch mit Uhrzeit dahinter.
func parseGermanDate(value string) string {
	if found := withTime.FindStringSubmatch(value); found != nil {
		value = found[1]
	}
	for _, layout := range []string{"02.01.2006", "02.01.06", isoDate} {
		if t, err := time.Parse(layout, value); err == nil && t.Year() >= 2000 {
			return t.Format(isoDate)
		}
	}
	return ""
}

var amountPattern = regexp.MustCompile(`^([+-]?)(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{1,2}))?$`)
var plainAmountPattern = regexp.MustCompile(`^([+-]?)(\d+|\d{1,3}(?:,\d{3})+)\.(\d{1,2})$`)

// parseGermanAmount wandelt "1.234,56", "1,234.56" oder "-1234.56" verlustfrei in Cent um.
func parseGermanAmount(value string) (int64, error) {
	value = strings.NewReplacer(" ", "", "\u00a0", "", "€", "", "EUR", "", "−", "-").Replace(value)
	parts := amountPattern.FindStringSubmatch(value)
	if parts == nil {
		parts = plainAmountPattern.FindStringSubmatch(value)
	}
	if parts == nil {
		return 0, fmt.Errorf("Betrag %q ungültig", value)
	}
	cents := parts[3]
	for len(cents) < 2 {
		cents += "0"
	}
	amount, err := strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(parts[2])+cents, 10, 64)
	if err != nil || amount > maxTotal {
		return 0, fmt.Errorf("Betrag %q ungültig", value)
	}
	if parts[1] == "-" {
		amount = -amount
	}
	return amount, nil
}
