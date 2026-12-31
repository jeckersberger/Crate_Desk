package application

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/jung-kurt/gofpdf/v2"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// line fasst eine Buchung für den Vergleich zusammen.
func line(tx *domain.BankTransaction) string {
	return fmt.Sprintf("%s %s %d %s", tx.BookingDate, tx.ValueDate, tx.Amount, tx.CounterpartyName)
}

func expectLines(t *testing.T, got []*domain.BankTransaction, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		for _, tx := range got {
			t.Logf("%s | %s | %s", line(tx), tx.Reference, tx.CounterpartyIBAN)
		}
		t.Fatalf("%d Buchungen, erwartet %d", len(got), len(want))
	}
	for i, tx := range got {
		if line(tx) != want[i] {
			t.Errorf("Buchung %d:\n %s\nerwartet\n %s", i, line(tx), want[i])
		}
		if tx.Fingerprint == "" {
			t.Errorf("Buchung %d ohne Fingerabdruck", i)
		}
	}
}

func TestParseBankCSV_Formats(t *testing.T) {
	tests := map[string]struct {
		file    string
		want    []string
		skipped int
	}{
		"Komma, englisch": {"\"Booking Date\",\"Value Date\",\"Partner Name\",\"Partner Iban\",Type,\"Payment Reference\",\"Account Name\",\"Amount (EUR)\"\n" +
			"2026-05-02,2026-05-03,\"Müller, Eva\",DE02120300000000202051,Credit,\"RE 1\",Haupt,1234.5\n2026-05-04,2026-05-04,Tankstelle,,Debit,,Haupt,-50.0\n",
			[]string{"2026-05-02 2026-05-03 123450 Müller, Eva", "2026-05-04 2026-05-04 -5000 Tankstelle"}, 0},
		"Vorgemerktes und Empfänger": {"\"Girokonto\";\"DE00\"\n\"\"\n\"Buchungsdatum\";\"Wertstellung\";\"Status\";\"Zahlungspflichtige*r\";\"Zahlungsempfänger*in\";\"Verwendungszweck\";\"Umsatztyp\";\"IBAN\";\"Betrag (€)\"\n" +
			"\"04.05.26\";\"04.05.26\";\"Gebucht\";\"Meine Firma\";\"Tankstelle\";\"Diesel\";\"Ausgang\";\"DE1\";\"-50,00\"\n\"05.05.26\";\"\";\"Vorgemerkt\";\"A\";\"B\";\"C\";\"Eingang\";\"DE1\";\"9,00\"\n",
			[]string{"2026-05-04 2026-05-04 -5000 Tankstelle"}, 1},
		"Soll und Haben getrennt": {"Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;Soll;Haben;Währung\n02.05.2026;;Müller;RE 1;;100,00;EUR\n04.05.2026;;Bank;Entgelt;-3,50;;EUR\n05.05.2026;;Bank;Entgelt;3,50;;EUR\n",
			[]string{"2026-05-02  10000 ", "2026-05-04  -350 ", "2026-05-05  -350 "}, 0},
		"Kennzeichen S und H": {"Buchungstag\tName\tUmsatz\tS/H\n02.05.2026\tMüller\t100,00\tH\n04.05.2026\tBank\t3,50\tS\n", []string{"2026-05-02  10000 Müller", "2026-05-04  -350 Bank"}, 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rows, skipped, err := parseBankCSV([]byte(tt.file))
			if err != nil {
				t.Fatal(err)
			}
			expectLines(t, rows, tt.want...)
			if len(skipped) != tt.skipped {
				t.Errorf("übersprungen: %+v", skipped)
			}
		})
	}
}

func camt(closing string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.08"><BkToCstmrStmt><Stmt>
<Bal><Tp><CdOrPrtry><Cd>PRCD</Cd></CdOrPrtry></Tp><Amt Ccy="EUR">1000.00</Amt><CdtDbtInd>CRDT</CdtDbtInd></Bal>
<Bal><Tp><CdOrPrtry><Cd>CLBD</Cd></CdOrPrtry></Tp><Amt Ccy="EUR">` + closing + `</Amt><CdtDbtInd>CRDT</CdtDbtInd></Bal>
<Ntry><Amt Ccy="EUR">100.00</Amt><CdtDbtInd>CRDT</CdtDbtInd><Sts><Cd>BOOK</Cd></Sts><BookgDt><Dt>2026-05-02</Dt></BookgDt><ValDt><Dt>2026-05-03</Dt></ValDt>
<NtryDtls><TxDtls><Refs><EndToEndId>NOTPROVIDED</EndToEndId></Refs><RltdPties><Dbtr><Pty><Nm>Müller GmbH</Nm></Pty></Dbtr><DbtrAcct><Id><IBAN>DE02120300000000202051</IBAN></Id></DbtrAcct><Cdtr><Pty><Nm>Ich</Nm></Pty></Cdtr></RltdPties><RmtInf><Ustrd>Rechnung RE-2026-00001</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>
<Ntry><Amt Ccy="EUR">50.5</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts>BOOK</Sts><BookgDt><DtTm>2026-05-04T10:00:00</DtTm></BookgDt>
<NtryDtls><TxDtls><RltdPties><Cdtr><Nm>Tankstelle</Nm></Cdtr></RltdPties></TxDtls></NtryDtls><AddtlNtryInf>Kartenzahlung</AddtlNtryInf></Ntry>
<Ntry><Amt Ccy="EUR">7.00</Amt><CdtDbtInd>CRDT</CdtDbtInd><Sts>PDNG</Sts></Ntry>
</Stmt></BkToCstmrStmt></Document>`
}

func TestParseBankCAMT(t *testing.T) {
	rows, skipped, err := parseStatement(context.Background(), []byte(camt("1049.50")))
	if err != nil {
		t.Fatal(err)
	}
	expectLines(t, rows, "2026-05-02 2026-05-03 10000 Müller GmbH", "2026-05-04  -5050 Tankstelle")
	if rows[0].Reference != "Rechnung RE-2026-00001" || rows[0].CounterpartyIBAN != "DE02120300000000202051" || rows[1].Reference != "Kartenzahlung" || len(skipped) != 1 {
		t.Fatalf("%+v %+v %+v", rows[0], rows[1], skipped)
	}
	for name, file := range map[string]string{"Saldo falsch": camt("1050.00"), "anderes XML": "<a/>", "abgeschnitten": camt("1049.50")[:400], "MT940": ":20:STARTUMS\n:25:1/2\n"} {
		if _, _, err := parseStatement(context.Background(), []byte(file)); err == nil {
			t.Errorf("%s angenommen", name)
		}
	}
}

func TestParseBankZip(t *testing.T) {
	pack := func(files ...string) []byte {
		var buffer bytes.Buffer
		w := zip.NewWriter(&buffer)
		for i := 0; i < len(files); i += 2 {
			entry, err := w.Create(files[i])
			if err != nil {
				t.Fatal(err)
			}
			_, _ = entry.Write([]byte(files[i+1]))
		}
		_ = w.Close()
		return buffer.Bytes()
	}
	rows, _, err := parseStatement(context.Background(), pack("a.xml", camt("1049.50"), "b.xml", camt("1049.50"), "lies.txt", "x"))
	if err != nil || len(rows) != 2 {
		t.Fatalf("%d Buchungen, %v", len(rows), err)
	}
	if _, _, err := parseStatement(context.Background(), pack("lies.txt", "x")); err == nil {
		t.Fatal("ZIP ohne Auszug angenommen")
	}
}

const (
	volksbank = `                                 Musterbank eG                              Kontoauszug Nr. 5/2026
 Bu-Tag Wert   Vorgang
                                              alter Kontostand vom 30.12.2025                    1.000,00 H
 31.12. 31.12. Überweisungsgutschr.                                                                100,00 H
               Müller GmbH
               RE-2025-00001
               IBAN: DE02 1203 0000 0000 2020 51
 04.01. 05.01. Basislastschrift                                                       50,50 S
               Stadtwerke
               Strom 12/2025 Betrag 50,50
                                              Übertrag auf Blatt 2                               1.049,50 H
` + "\f" + `                                              Übertrag von Blatt 1                               1.049,50 H
 05.01. 05.01. Kartenzahlung                                                          49,50 S
               Tankstelle
                                              neuer Kontostand vom 05.01.2026                    1.000,00 H
 Der angegebene Kontostand berücksichtigt nicht die Wertstellung.
`
	sparkasse = `Datum      Erläuterung                                                            Betrag Soll EUR   Betrag Haben EUR
           Kontostand am 30.04.2026, Auszug Nr. 4                                                           1.234,56
02.05.2026 Gutschr. Überweisung                                                                               100,00
           Müller GmbH RE 1
04.05.2026 Lastschrift
           Stadtwerke Strom                                                             -50,00
05.05.2026 Entgelt                                                                        5,00
           Kontostand am 29.05.2026 um 18:01 Uhr                                                            1.279,56
`
	ing = `Girokonto Nummer 123                        Alter Saldo     1.000,00 Euro
Kontoauszug Mai 2026                         Neuer Saldo     1.050,00 Euro
Buchung     Buchung / Verwendungszweck                          Betrag (EUR)
Valuta
02.05.2026  Gutschrift Eva Müller                                    100,00
02.05.2026  RE-2026-00001
            Referenz: NOTPROVIDED
04.05.2026  Lastschrift Stadtwerke                                   -50,00
05.05.2026  Strom Mai
Neuer Saldo                                                        1.050,00
`
	commerzbank = `Angaben zu den Umsätzen                    Valuta      zu Ihren Lasten    zu Ihren Gunsten
Alter Kontostand vom 30.04.2026                                                    1.000,00
Buchungsdatum: 02.05.2026
Müller GmbH                                02.05                                     100,00
RE-2026-00001
Stadtwerke                                 02.05                50,00-
Buchungsdatum: 04.05.2026
Tankstelle                                 04.05                20,00-
Neuer Kontostand vom 29.05.2026                                                    1.030,00
`
	running = `Kontoauszug 05/2026
Anfangssaldo 30.04.2026                        1.000,00 EUR
02.05.2026  Überweisung Müller GmbH     +100,00 EUR      1.100,00 EUR
04.05.2026  Kartenzahlung Tankstelle     -50,00 EUR      1.050,00 EUR
Endsaldo 29.05.2026                            1.050,00 EUR
`
)

func TestParseBankPDF(t *testing.T) {
	tests := map[string]struct {
		text string
		want []string
	}{
		"Kennzeichen S und H, Jahreswechsel, zwei Seiten": {volksbank, []string{"2025-12-31 2025-12-31 10000 Müller GmbH", "2026-01-04 2026-01-05 -5050 Stadtwerke", "2026-01-05 2026-01-05 -4950 Tankstelle"}},
		"Spalten Soll und Haben":                          {sparkasse, []string{"2026-05-02  10000 Müller GmbH RE 1", "2026-05-04  -5000 Stadtwerke Strom", "2026-05-05  -500 "}},
		"Kontostände oben, Valuta darunter":               {ing, []string{"2026-05-02 2026-05-02 10000 Eva Müller", "2026-05-04 2026-05-05 -5000 Stadtwerke"}},
		"Buchungsdatum als Zwischenzeile":                 {commerzbank, []string{"2026-05-02  10000 Müller GmbH", "2026-05-02  -5000 Stadtwerke", "2026-05-04  -2000 Tankstelle"}},
		"laufender Kontostand am Ende":                    {running, []string{"2026-05-02  10000 Müller GmbH", "2026-05-04  -5000 Tankstelle"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rows, _, err := parseBankPDF(tt.text)
			if err != nil {
				t.Fatal(err)
			}
			expectLines(t, rows, tt.want...)
		})
	}
	rows, _, err := parseBankPDF(volksbank)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].CounterpartyIBAN != "DE02120300000000202051" || !strings.Contains(rows[0].Reference, "RE-2025-00001") {
		t.Errorf("%+v", rows[0])
	}
	if strings.Contains(rows[2].Reference, "berücksichtigt") {
		t.Errorf("Fußzeile in der Buchung: %q", rows[2].Reference)
	}
}

// Was nicht aufgeht, darf nie übernommen werden.
func TestParseBankPDF_Rejects(t *testing.T) {
	for name, text := range map[string]string{
		"Buchung fehlt":         strings.Replace(volksbank, " 05.01. 05.01. Kartenzahlung ", "       Kartenzahlung ", 1),
		"Betrag falsch gelesen": strings.Replace(sparkasse, " 100,00", " 700,00", 1),
		"kein Kontostand":       "Kontoauszug\n02.05.2026 Gutschrift Müller GmbH RE 1 und noch etwas Text 100,00\n",
		"eingescannt":           "\f\f",
		"keine Buchungen":       "Alter Kontostand vom 30.04.2026 10,00 H\nNeuer Kontostand vom 29.05.2026 10,00 H\nein paar Worte mehr\n",
	} {
		if rows, _, err := parseBankPDF(text); err == nil {
			t.Errorf("%s: %d Buchungen angenommen", name, len(rows))
		}
	}
}

func TestParseStatement_RealPDF(t *testing.T) {
	if version, err := exec.Command("pdftotext", "-v").CombinedOutput(); err != nil || !strings.Contains(string(version), "poppler") {
		t.Skip("pdftotext von Poppler fehlt; es liegt im Abbild des Dienstes")
	}
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetFont("Courier", "", 7)
	encode := pdf.UnicodeTranslatorFromDescriptor("")
	for _, page := range strings.Split(volksbank, "\f") {
		pdf.AddPage()
		for _, text := range strings.Split(page, "\n") {
			pdf.CellFormat(0, 4, encode(text), "", 1, "L", false, 0, "")
		}
	}
	var file bytes.Buffer
	if err := pdf.Output(&file); err != nil {
		t.Fatal(err)
	}
	rows, _, err := parseStatement(context.Background(), file.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	expectLines(t, rows, "2025-12-31 2025-12-31 10000 Müller GmbH", "2026-01-04 2026-01-05 -5050 Stadtwerke", "2026-01-05 2026-01-05 -4950 Tankstelle")
	if _, _, err := parseStatement(context.Background(), []byte("%PDF-1.4 kaputt")); err == nil {
		t.Fatal("kaputte PDF angenommen")
	}
}

func TestSplitKnown(t *testing.T) {
	make := func(fingerprint, name string, amount int64) *domain.BankTransaction {
		return &domain.BankTransaction{BookingDate: "2026-05-02", Currency: "EUR", Amount: amount, CounterpartyName: name, Reference: "SEPA Überweisung Rechnung 2026", Fingerprint: fingerprint}
	}
	stored := []*domain.BankTransaction{make("csv1", "Müller GmbH", 5000), make("csv2", "Schmidt", 5000), make("csv3", "", 700)}
	fresh, known, doubtful := splitKnown([]*domain.BankTransaction{
		make("csv2", "Schmidt", 5000),      // dieselbe Datei
		make("pdf1", "MÜLLER GMBH", 5000),  // anderes Format, gleicher Name
		make("pdf2", "Wagner", 5000),       // dritte Zahlung über denselben Betrag
		make("pdf3", "Unbekanntes", 700),   // nur Tag und Betrag gleich
		make("pdf4", "Müller GmbH", 12345), // anderer Betrag
	}, stored)
	if known != 2 || len(doubtful) != 1 || doubtful[0].Fingerprint != "pdf3" || len(fresh) != 2 || fresh[0].Fingerprint != "pdf2" || fresh[1].Fingerprint != "pdf4" {
		t.Fatalf("neu %d, bekannt %d, fraglich %+v", len(fresh), known, doubtful)
	}
}

// Derselbe Kunde zahlt am selben Tag zwei gleich hohe Rechnungen; die zweite steht erst im nächsten Auszug.
func TestSplitKnown_SameCustomerPaysTwoInvoices(t *testing.T) {
	make := func(fingerprint, reference string) *domain.BankTransaction {
		return &domain.BankTransaction{BookingDate: "2026-05-02", Currency: "EUR", Amount: 5000, CounterpartyName: "Müller GmbH", CounterpartyIBAN: "DE02120300000000202051", Reference: reference, Fingerprint: fingerprint}
	}
	for reference, doubt := range map[string]bool{
		"Rechnung RE-2026-00304": true,
		"RE 2026 00303 danke":    false, // anders geschrieben
		"RE202600303":            false, // zusammengeschrieben
		"Vielen Dank 2026":       false, // ohne Nummer entscheidet die IBAN
	} {
		_, known, doubtful := splitKnown([]*domain.BankTransaction{make("neu", reference)}, []*domain.BankTransaction{make("alt", "Rechnung RE-2026-00303")})
		if (len(doubtful) == 1) != doubt || (known == 1) == doubt {
			t.Errorf("%s: bekannt %d, fraglich %d", reference, known, len(doubtful))
		}
	}
}
