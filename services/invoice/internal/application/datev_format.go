package application

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// DATEV-Format "Buchungsstapel" (EXTF, Versionsnummer 700, Formatversion 13).
// Quelle: developer.datev.de, Dateiformate > DATEV-Format, Kopfzeile und
// Buchungsstapel; Zeichensatz Codepage 1252, Zeilenende CR/LF.
const (
	datevColumns      = 125
	datevMaxAmount    = 999_999_999_999 // zehn Vorkommastellen
	datevTextLimit    = 60
	datevVoucherLimit = 36
	datevVatIDLimit   = 15
)

// Feldnummern des Buchungsstapels laut Formatbeschreibung.
const (
	fieldAmount         = 1
	fieldSide           = 2
	fieldAccount        = 7
	fieldContraAccount  = 8
	fieldVoucherDate    = 10
	fieldVoucherNumber  = 11
	fieldBookingText    = 14
	fieldEUVatID        = 40
	fieldBookingLocking = 114
)

// datevHeadings sind die 125 Spaltenüberschriften der amtlichen Musterdatei.
var datevHeadings = strings.Join([]string{
	"Umsatz (ohne Soll/Haben-Kz);Soll/Haben-Kennzeichen;WKZ Umsatz;Kurs;Basis-Umsatz;WKZ Basis-Umsatz;Konto;Gegenkonto (ohne BU-Schlüssel);BU-Schlüssel",
	"Belegdatum;Belegfeld 1;Belegfeld 2;Skonto;Buchungstext;Postensperre;Diverse Adressnummer;Geschäftspartnerbank;Sachverhalt;Zinssperre;Beleglink",
	repeated(8, "Beleginfo - Art %d;Beleginfo - Inhalt %d"),
	"KOST1 - Kostenstelle;KOST2 - Kostenstelle;Kost-Menge;EU-Land u. UStID (Bestimmung);EU-Steuersatz (Bestimmung);Abw. Versteuerungsart",
	"Sachverhalt L+L;Funktionsergänzung L+L;BU 49 Hauptfunktionstyp;BU 49 Hauptfunktionsnummer;BU 49 Funktionsergänzung",
	repeated(20, "Zusatzinformation - Art %d;Zusatzinformation- Inhalt %d"),
	"Stück;Gewicht;Zahlweise;Forderungsart;Veranlagungsjahr;Zugeordnete Fälligkeit;Skontotyp;Auftragsnummer;Buchungstyp;USt-Schlüssel (Anzahlungen)",
	"EU-Land (Anzahlungen);Sachverhalt L+L (Anzahlungen);EU-Steuersatz (Anzahlungen);Erlöskonto (Anzahlungen);Herkunft-Kz;Buchungs GUID;KOST-Datum",
	"SEPA-Mandatsreferenz;Skontosperre;Gesellschaftername;Beteiligtennummer;Identifikationsnummer;Zeichnernummer;Postensperre bis",
	"Bezeichnung SoBil-Sachverhalt;Kennzeichen SoBil-Buchung;Festschreibung;Leistungsdatum;Datum Zuord. Steuerperiode;Fälligkeit;Generalumkehr (GU)",
	"Steuersatz;Land;Abrechnungsreferenz;BVV-Position;EU-Land u. UStID (Ursprung);EU-Steuersatz (Ursprung);Abw. Skontokonto",
}, ";")

// datevTextFields sind die Textfelder; sie stehen auch leer in Anführungszeichen.
var datevTextFields = func() (fields [datevColumns + 1]bool) {
	for _, span := range [][2]int{{2, 3}, {6, 6}, {9, 9}, {11, 12}, {14, 14}, {16, 16}, {19, 38}, {40, 40}, {42, 42}, {44, 44}, {48, 87}, {91, 91},
		{95, 96}, {98, 98}, {102, 103}, {105, 105}, {107, 107}, {109, 110}, {112, 112}, {118, 118}, {120, 121}, {123, 123}} {
		for field := span[0]; field <= span[1]; field++ {
			fields[field] = true
		}
	}
	return fields
}()

func repeated(count int, pattern string) string {
	parts := make([]string, count)
	for i := range parts {
		parts[i] = fmt.Sprintf(pattern, i+1, i+1)
	}
	return strings.Join(parts, ";")
}

// datevBooking ist eine Buchungszeile: Forderung im Soll (S) oder Haben (H)
// gegen ein Erlöskonto, Bruttobetrag immer positiv.
type datevBooking struct {
	amount        int64
	debit         bool
	debtorAccount int64
	revenue       int64
	date          string
	number        string
	text          string
	euVatID       string
}

// writeDatevHeader schreibt die Kopfzeile mit 31 Feldern.
func writeDatevHeader(buffer *bytes.Buffer, settings *domain.DatevSettings, created, yearStart, from, to time.Time) {
	const day = "20060102"
	fmt.Fprintf(buffer, `"EXTF";700;21;"Buchungsstapel";13;%s%03d;;"";"";"";%d;%d;%s;%d;%s;%s;"Rechnungsausgang";"";1;0;0;"EUR";;"";;;"%s";;;"";"CrateDesk"`+"\r\n",
		created.Format("20060102150405"), created.Nanosecond()/int(time.Millisecond), settings.ConsultantNumber, settings.ClientNumber,
		yearStart.Format(day), settings.AccountLength, from.Format(day), to.Format(day), strings.TrimPrefix(settings.ChartOfAccounts, "skr"))
	buffer.WriteString(datevHeadings + "\r\n")
}

// writeDatevBooking schreibt eine Zeile mit allen 125 Feldern. Das Feld
// BU-Schlüssel bleibt leer: Die Erlöskonten 8400/8300/8336/8337 (SKR04
// 4400/4300/4336/4337) sind Automatikkonten und errechnen die Steuer selbst;
// Steuerschlüssel sind laut DATEV (Dok. 0907048) dort nicht zulässig.
func writeDatevBooking(buffer *bytes.Buffer, booking datevBooking) {
	side := "H"
	if booking.debit {
		side = "S"
	}
	values := map[int]string{
		fieldAmount: formatDatevAmount(booking.amount), fieldSide: side,
		fieldAccount: strconv.FormatInt(booking.debtorAccount, 10), fieldContraAccount: strconv.FormatInt(booking.revenue, 10),
		fieldVoucherDate: formatDatevDate(booking.date), fieldVoucherNumber: datevVoucher(booking.number),
		fieldBookingText: datevText(booking.text, datevTextLimit), fieldEUVatID: booking.euVatID,
		fieldBookingLocking: "0", // Die Steuerberatung schreibt nach ihrer Prüfung fest.
	}
	for field := 1; field <= datevColumns; field++ {
		if field > 1 {
			buffer.WriteByte(';')
		}
		if datevTextFields[field] {
			buffer.WriteString(`"` + strings.ReplaceAll(values[field], `"`, `""`) + `"`)
		} else {
			buffer.WriteString(values[field])
		}
	}
	buffer.WriteString("\r\n")
}

// datevText entfernt Steuerzeichen und Zeilenumbrüche, ersetzt in Codepage 1252
// fehlende Zeichen und kürzt zeichenweise.
func datevText(value string, limit int) string {
	var text strings.Builder
	for _, char := range norm.NFC.String(strings.Join(strings.Fields(value), " ")) {
		if unicode.IsControl(char) {
			continue
		}
		text.WriteRune(datevRune(char))
	}
	if runes := []rune(text.String()); len(runes) > limit {
		return strings.TrimSpace(string(runes[:limit]))
	}
	return text.String()
}

func datevRune(char rune) rune {
	if _, ok := charmap.Windows1252.EncodeRune(char); ok {
		return char
	}
	// "ř" wird zu "r"; ohne Grundbuchstaben bleibt ein Fragezeichen.
	base := []rune(norm.NFD.String(string(char)))[0]
	if _, ok := charmap.Windows1252.EncodeRune(base); ok {
		return base
	}
	return '?'
}

// datevVoucher bildet Belegfeld 1. Erlaubt sind Buchstaben ohne Umlaute, Ziffern und $&%*+-/_.
func datevVoucher(number string) string {
	cleaned := strings.Map(func(char rune) rune {
		if char < unicode.MaxASCII && (unicode.IsLetter(char) || unicode.IsDigit(char) || strings.ContainsRune("$&%*+-/_", char)) {
			return char
		}
		return '_'
	}, number)
	return cleaned[:min(len(cleaned), datevVoucherLimit)]
}

// formatDatevAmount wandelt Cent in das DATEV-Format (12345 -> "123,45").
func formatDatevAmount(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d,%02d", sign, cents/100, cents%100)
}

// formatDatevDate wandelt JJJJ-MM-TT in TTMM; das Jahr folgt aus dem Wirtschaftsjahr im Kopf.
func formatDatevDate(date string) string {
	t, err := time.Parse(isoDate, date)
	if err != nil {
		return ""
	}
	return t.Format("0201")
}
