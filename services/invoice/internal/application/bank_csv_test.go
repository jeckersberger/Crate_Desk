package application

import (
	"testing"

	"github.com/google/uuid"
	"golang.org/x/text/encoding/charmap"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func TestFindMatch_NumberBeatsSameAmount(t *testing.T) {
	named := &domain.Invoice{ID: uuid.New(), InvoiceNumber: "RE-2026-00061", CustomerName: "Eventhaus Nord GmbH", TotalGross: 64642}
	sameAmount := &domain.Invoice{ID: uuid.New(), InvoiceNumber: "RE-2026-00010", CustomerName: "Eventhaus Nord GmbH", TotalGross: 20000}
	invoices := []*domain.Invoice{sameAmount, named}
	tx := &domain.BankTransaction{Amount: 20000, Currency: "EUR", Reference: "RE 2026 00061 Anzahlung", CounterpartyName: "Eventhaus Nord GmbH"}
	first := func() *domain.Invoice {
		for _, step := range matchSteps {
			if inv := findMatch(tx, invoices, map[uuid.UUID]bool{}, step.rule); inv != nil {
				return inv
			}
		}
		return nil
	}
	if got := first(); got != named {
		t.Fatalf("Vorschlag %+v, erwartet die genannte Rechnung", got)
	}
	tx.Reference = "Anzahlung"
	if got := first(); got != sameAmount {
		t.Fatalf("Vorschlag %+v, erwartet die Rechnung mit gleichem Betrag", got)
	}
}

func TestParseBankCSV(t *testing.T) {
	export := "Kontonummer;DE00\r\nZeitraum;Mai\r\n\r\n" +
		"Buchungstag;Wertstellung;Beguenstigter/Zahlungspflichtiger;Verwendungszweck;Betrag;Währung\r\n" +
		"02.05.2026;03.05.2026;Müller;\"RE 1; danke\";1.234,56;EUR\r\n" +
		"03.05.26;;Miete;Büro;-800,00;EUR\r\n" +
		"kein Datum;;x;y;1,00;EUR\r\n" +
		"04.05.2026;;x;y;abc;EUR\r\n"
	latin, err := charmap.Windows1252.NewEncoder().String(export)
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{"UTF-8 mit BOM": "\uFEFF" + export, "Windows-1252": latin} {
		rows, skipped, err := parseBankCSV([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(rows) != 2 || len(skipped) != 2 {
			t.Fatalf("%s: %d Buchungen, %d übersprungen", name, len(rows), len(skipped))
		}
		if rows[0].Amount != 123456 || rows[0].BookingDate != "2026-05-02" || rows[0].CounterpartyName != "Müller" || rows[0].Reference != "RE 1; danke" {
			t.Fatalf("%s: %+v", name, rows[0])
		}
		if rows[1].Amount != -80000 || rows[1].BookingDate != "2026-05-03" {
			t.Fatalf("%s: %+v", name, rows[1])
		}
	}
	if _, _, err := parseBankCSV([]byte("foo;bar\n1;2\n")); err == nil {
		t.Fatal("unbrauchbare Datei muss abgelehnt werden")
	}
}

func TestParseGermanAmount(t *testing.T) {
	for value, want := range map[string]int64{"1.234,56": 123456, "-0,01": -1, "+5": 500, "12,5 €": 1250, "1234.56": 123456, "1.234": 123400} {
		if got, err := parseGermanAmount(value); err != nil || got != want {
			t.Errorf("%q = %d, %v; erwartet %d", value, got, err, want)
		}
	}
	for _, value := range []string{"", "1,234", "1.23,00", "99999999999999999999,00", "NaN", "1e5"} {
		if got, err := parseGermanAmount(value); err == nil {
			t.Errorf("%q angenommen als %d", value, got)
		}
	}
}
