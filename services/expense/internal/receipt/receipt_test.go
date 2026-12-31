package receipt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/doctext"
)

var today = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)

func read(text string, scanned bool) *Result {
	doc := doctext.Document{Scanned: scanned}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			doc.Lines = append(doc.Lines, doctext.Line{Text: line})
		}
	}
	return Read(doc, today)
}

// expect vergleicht die Angaben; "?" am Ende heißt: richtig, aber zu prüfen.
func expect(t *testing.T, r *Result, want map[string]string) {
	t.Helper()
	rate := ""
	if r.VATRate != nil {
		rate = number(int64(*r.VATRate))
	}
	got := map[string]string{
		"type": r.ExpenseType, "vendor": r.Vendor, "vendor_vat_id": r.VendorVATID, "vendor_iban": r.VendorIBAN, "receipt_number": r.ReceiptNumber, "expense_date": r.ExpenseDate,
		"due_date": r.DueDate, "paid_date": r.PaidDate, "payment_method": r.PaymentMethod, "amount": number(r.Amount), "vat_rate": rate, "hints": strings.Join(r.Hints, ","),
	}
	for field, value := range want {
		flagged := strings.HasSuffix(value, "?")
		if value = strings.TrimSuffix(value, "?"); got[field] != value || slices.Contains(r.Unsure, field) != flagged {
			t.Errorf("%s: %q (zu prüfen: %v), erwartet %q (%v)", field, got[field], slices.Contains(r.Unsure, field), value, flagged)
		}
	}
}

func number(n int64) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return number(n/10) + string(rune('0'+n%10))
}

const invoice = `Kabelhandel Nord GmbH · Hafenstraße 12 · 20457 Hamburg
Muster Veranstaltungstechnik
Lange Gasse 3
12345 Musterstadt
                                                      Rechnungsnummer: RE-2026-1187
                                                      Rechnungsdatum: 03.12.2026
                                                      Lieferdatum: 01.12.2026
Pos   Artikel                      Menge     Einzelpreis       Gesamt
1     XLR-Kabel 10 m                  20         12,50 €     250,00 €
2     Schuko-Verlängerung 25 m        10         24,90 €     249,00 €
                                   Zwischensumme netto     499,00 €
                                        zzgl. 19 % USt.     94,81 €
                                           Gesamtbetrag    593,81 €
Zahlbar bis 17.12.2026 ohne Abzug.
Kabelhandel Nord GmbH · USt-IdNr. DE136695976 · IBAN DE89 3704 0044 0532 0130 00 · BIC COBADEFFXXX`

func TestInvoice(t *testing.T) {
	expect(t, read(invoice, false), map[string]string{
		"type": "invoice", "vendor": "Kabelhandel Nord GmbH", "vendor_vat_id": "DE136695976", "vendor_iban": "DE89370400440532013000", "receipt_number": "RE-2026-1187",
		"expense_date": "2026-12-03", "due_date": "2026-12-17", "paid_date": "", "payment_method": "bank_transfer", "amount": "59381", "vat_rate": "1900", "hints": "",
	})
	if r := read(invoice, false); len(r.Unsure) != 0 {
		t.Errorf("eindeutige Rechnung markiert: %v", r.Unsure)
	}
}

func TestTableHeadings(t *testing.T) {
	expect(t, read(`LichtWerk AG
Industrieweg 8, 70565 Stuttgart
An
Beispiel Events GmbH
10115 Berlin
Rechnung Nr.       Datum           Kunden-Nr.     Bestellung vom
2026/00456         28.11.2026      D-8841         20.11.2026
Bezeichnung               Netto     MwSt %      MwSt       Brutto
Moving Head            1.890,00         19    359,10     2.249,10
Rechnungsbetrag                                      EUR 2.249,10
Zahlungsziel: 14 Tage netto. IBAN: DE02120300000000202051
LichtWerk AG, Vorstand: M. Beispiel, USt-ID: DE 136 695 976`, false), map[string]string{
		"vendor": "LichtWerk AG", "receipt_number": "2026/00456", "expense_date": "2026-11-28", "due_date": "2026-12-12", "amount": "224910", "vat_rate": "1900", "vendor_vat_id": "DE136695976",
	})
}

func TestSmallBusinessAndDirectDebit(t *testing.T) {
	expect(t, read(`Tonstudio Berger
Ringstr. 5, 90402 Nürnberg
Beispiel Events GmbH
                              Nürnberg, den 5. Oktober 2026
Rechnung Nr. 17
Für die Betreuung am 26.09.2026 berechne ich:
Pauschale 350,00 Euro
Gemäß § 19 UStG wird keine Umsatzsteuer berechnet.`, false), map[string]string{
		"vendor": "Tonstudio Berger?", "receipt_number": "17", "expense_date": "2026-10-05", "amount": "35000", "vat_rate": "0", "payment_method": "?",
	})
	// Das Konto in der Rechnung gehört dem Kunden und nicht dem Lieferanten.
	expect(t, read(`Telko Muster
Rechnungsnummer: 7700123456        Rechnungsdatum: 04.12.2026
Summe netto                                      59,90 €
Umsatzsteuer 19 %                                11,38 €
Zu zahlender Betrag                              71,28 €
Den Betrag buchen wir am 14.12.2026 von Ihrem Konto DE89 3704 0044 0532 0130 00 ab (SEPA-Lastschrift).
Telko Muster GmbH, Funkallee 3, 53227 Bonn, Amtsgericht Bonn HRB 1, USt-IdNr.: DE136695976`, false), map[string]string{
		"vendor": "Telko Muster GmbH", "vendor_iban": "", "payment_method": "direct_debit", "due_date": "2026-12-14", "amount": "7128", "vat_rate": "1900",
	})
}

const slip = `          BAUMARKT MEYER
          90441 Nürnberg
GEWEBEBAND SCHW.               8,99 A
SPANPLATTE                    30,93 A
SUMME EUR                      39,92
Bar                            50,00
Rückgeld                       10,08
MwSt       Netto    Steuer    Brutto
A 19%      33,55      6,37     39,92
Datum 12.12.2026 14:32
Bon-Nr. 004711 Kasse 3`

func TestSlip(t *testing.T) {
	expect(t, read(slip, true), map[string]string{
		"type": "receipt", "vendor": "BAUMARKT MEYER?", "receipt_number": "004711", "expense_date": "2026-12-12", "paid_date": "2026-12-12", "payment_method": "cash", "amount": "3992", "vat_rate": "1900",
	})
	// Ohne lesbare Summe bleibt das Rückgeld und der gegebene Betrag außen vor.
	expect(t, read(strings.Replace(slip, "SUMME EUR                      39,92", "", 1), true), map[string]string{"amount": "3992"})
}

func TestMixedVATIsNeverGuessed(t *testing.T) {
	r := read(`Frischemarkt Weber
MINERALWASSER                 10,44 A
BREZELN                        7,90 B
SUMME                          18,34
Geg. VISA                      18,34
Steuer %   Netto   Steuer   Brutto
A= 19,0%    8,77     1,67    10,44
B=  7,0%    7,38     0,52     7,90
11.12.2026 09:03 Bon 5521`, false)
	expect(t, r, map[string]string{"amount": "1834", "vat_rate": "?", "hints": HintMixedVAT, "payment_method": "card"})
	if want := []VATLine{{1900, 1044, 167}, {700, 790, 52}}; !slices.Equal(r.VATLines, want) {
		t.Errorf("Aufteilung: %+v", r.VATLines)
	}
}

func TestDoubtIsFlagged(t *testing.T) {
	expect(t, read("Rechnung Nr. 5\nPosten eins   10,00\nPosten zwei   20,00", false), map[string]string{"amount": "2000?", "vat_rate": "?", "expense_date": "?"})
	expect(t, read("Cloud Inc.\nInvoice number 77\nInvoice date 2026-12-01\nTotal $25.00", false), map[string]string{"amount": "2500?", "hints": HintForeignCurrency})
	expect(t, read("Gutschrift\nRechnungsnummer 9\nGesamtbetrag 50,00 EUR", false), map[string]string{"amount": "5000?", "hints": HintCreditNote})
	expect(t, read("EU-Lieferant\nRechnungsbetrag 50,00 EUR\nReverse Charge, Steuerschuldnerschaft des Leistungsempfängers", false), map[string]string{"vat_rate": "0?", "hints": HintReverseCharge})
	// Falsche Prüfziffern werden nicht übernommen, sondern gemeldet.
	expect(t, read("IBAN DE88 3704 0044 0532 0130 00\nUSt-IdNr. DE136695977", true), map[string]string{"vendor_iban": "?", "vendor_vat_id": "?"})
	// Ein Datum in der Zukunft oder von vor Jahren ist kein sicheres Belegdatum.
	expect(t, read("Rechnungsdatum 03.12.2027", false), map[string]string{"expense_date": "?"})
	expect(t, read("Rechnungsdatum 03.12.2024", false), map[string]string{"expense_date": "2024-12-03?"})
	expect(t, read("", false), map[string]string{"amount": "0?", "vendor": "?", "expense_date": "?"})
}

func TestDateSpellings(t *testing.T) {
	for text, want := range map[string]string{
		"5. März 2026": "2026-03-05", "05.03.26": "2026-03-05", "5 Maerz 2026": "2026-03-05", "March 5, 2026": "2026-03-05", "2026-03-05": "2026-03-05", "05/03/2026": "2026-03-05",
		"1. Dezember 2026": "2026-12-01", "31.02.2026": "", "12.12.20261": "",
	} {
		if r := read("Rechnungsdatum: "+text, false); r.ExpenseDate != want {
			t.Errorf("%s: %q, erwartet %q", text, r.ExpenseDate, want)
		}
	}
}

func TestMisreadIBANIsCorrected(t *testing.T) {
	if got := findIBANs("IBAN DEB9 37O4 0044 0532 0130 00 BIC COBADEFFXXX"); !slices.Equal(got, []string{"DE89370400440532013000"}) {
		t.Errorf("%v", got)
	}
	if got := findIBANs("AT61 1904 3002 3457 3201, CH93 0076 2011 6238 5295 7"); len(got) != 2 {
		t.Errorf("%v", got)
	}
}

// Prüft die ganze Strecke mit echter Texterkennung, wo sie installiert ist.
func TestRealFiles(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("tesseract fehlt")
	}
	for name, want := range map[string]map[string]string{
		"baumarkt.png":   {"amount": "3992", "vat_rate": "1900", "expense_date": "2026-12-12", "receipt_number": "004711", "payment_method": "cash"},
		"kabel.pdf":      {"amount": "59381", "vat_rate": "1900", "vendor": "Kabelhandel Nord GmbH", "vendor_iban": "DE89370400440532013000"},
		"kabel.scan.pdf": {"amount": "59381", "vat_rate": "1900", "expense_date": "2026-12-03", "receipt_number": "RE-2026-1187"},
	} {
		content, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := doctext.Read(context.Background(), content)
		if errors.Is(err, doctext.ErrUnavailable) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Run(name, func(t *testing.T) { expect(t, Read(doc, today), want) })
	}
}
