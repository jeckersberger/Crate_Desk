package application

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"golang.org/x/text/encoding/charmap"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

var datevYear = DatevExportRequest{FromDate: "2026-01-01", ToDate: "2026-12-31"}

func datevRequest() UpdateDatevSettingsRequest {
	return UpdateDatevSettingsRequest{ConsultantNumber: 29098, ClientNumber: 55003, FiscalYearStartMonth: 1, AccountLength: 4,
		ChartOfAccounts: domain.ChartSKR03, CollectiveAccount: 10000}
}

func datevService(t *testing.T, store *datevStore, change func(*UpdateDatevSettingsRequest)) *DatevService {
	t.Helper()
	service := NewDatevService(store, zerolog.Nop())
	service.now = func() time.Time { return time.Date(2026, 12, 24, 9, 5, 7, 42_000_000, time.UTC) }
	req := datevRequest()
	if change != nil {
		change(&req)
	}
	if _, err := service.UpdateSettings(context.Background(), uuid.New(), req); err != nil {
		t.Fatal(err)
	}
	return service
}

func export(t *testing.T, service *DatevService, req DatevExportRequest) (*DatevFile, [][]string) {
	t.Helper()
	file, err := service.Export(context.Background(), uuid.New(), req)
	if err != nil {
		t.Fatal(err)
	}
	text, err := charmap.Windows1252.NewDecoder().Bytes(file.Data)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(text), "\r\n"), "\r\n")
	rows := make([][]string, len(lines))
	for i, line := range lines {
		rows[i] = strings.Split(line, ";") // Testdaten enthalten kein Semikolon im Text.
	}
	return file, rows[2:]
}

func wantError(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("Fehler mit %q erwartet, war: %v", part, err)
	}
}

func customer() *uuid.UUID { id := uuid.New(); return &id }

// TestDatevFileMatchesSample vergleicht die ganze Datei mit einer von Hand
// geprüften Beispieldatei. Sie liegt als UTF-8 mit LF im Repository und wird
// hier in das DATEV-Zeichenformat (Codepage 1252, CR/LF) übertragen.
func TestDatevFileMatchesSample(t *testing.T) {
	store := newDatevStore()
	first, second := customer(), customer()
	plain := store.add(domain.Invoice{InvoiceNumber: "RE-2026-00001", InvoiceDate: "2026-01-05", CustomerID: first, CustomerName: "Müller & Söhne GmbH"}, [2]int64{10000, 1900})
	store.add(domain.Invoice{InvoiceNumber: "RE-2026-00002", InvoiceDate: "2026-02-10", CustomerID: second, CustomerName: "Müller & Söhne GmbH"}, [2]int64{20000, 1900}, [2]int64{5000, 700})
	store.reverse(plain, "ST-2026-00001", "2026-02-11")
	store.add(domain.Invoice{InvoiceNumber: "RE-2026-00003", InvoiceDate: "2026-03-01", CustomerID: customer(), CustomerName: `Bühne "Süd" Wien`, CustomerVatID: "ATU 12345678", IsReverseCharge: true}, [2]int64{30000, 0})
	store.add(domain.Invoice{InvoiceNumber: "RE-2026-00004", InvoiceDate: "2026-03-02", CustomerID: customer(), CustomerName: "Bau AG", CustomerVatID: "DE123456789", IsReverseCharge: true}, [2]int64{40000, 0})
	store.add(domain.Invoice{InvoiceNumber: "RE-2026-00005", InvoiceDate: "2026-03-03", CustomerName: "Verein Dvořák 演"}, [2]int64{1234, 0})
	store.add(domain.Invoice{InvoiceNumber: "RE-2026-00006", InvoiceDate: "2026-03-04", CustomerID: customer(), CustomerName: "Kleinkundin", Kleinunternehmer: true}, [2]int64{9999, 0})
	store.add(domain.Invoice{InvoiceNumber: "GS-2026-00001", InvoiceDate: "2026-12-31", InvoiceType: domain.InvoiceTypeCreditNote, CustomerID: second, CustomerName: "Müller & Söhne GmbH"}, [2]int64{1000, 1900})
	store.add(domain.Invoice{InvoiceNumber: "PF-2026-00001", InvoiceDate: "2026-04-01", InvoiceType: domain.InvoiceTypeProforma, CustomerName: "Proforma"}, [2]int64{1000, 1900})
	store.add(domain.Invoice{InvoiceDate: "2026-04-01", Status: domain.StatusDraft, CustomerName: "Entwurf"}, [2]int64{1000, 1900})

	file, _ := export(t, datevService(t, store, nil), datevYear)
	path := filepath.Join("testdata", "EXTF_Buchungsstapel.csv")
	if os.Getenv("UPDATE_DATEV_SAMPLE") == "1" {
		text, _ := charmap.Windows1252.NewDecoder().Bytes(file.Data)
		if err := os.WriteFile(path, bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sample, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sample = bytes.ReplaceAll(bytes.ReplaceAll(sample, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
	want, err := charmap.Windows1252.NewEncoder().Bytes(sample)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file.Data, want) {
		t.Fatalf("Datei weicht von der Beispieldatei ab:\n%s", file.Data)
	}
	if file.Name != "EXTF_Buchungsstapel_20260101_20261231.csv" || file.Bookings != 9 || file.Review != 1 {
		t.Fatalf("Angaben zur Datei falsch: %s %d %d", file.Name, file.Bookings, file.Review)
	}
}

func TestDatevEveryRowHasAllColumns(t *testing.T) {
	store := newDatevStore()
	store.add(domain.Invoice{InvoiceNumber: "RE-1", InvoiceDate: "2026-01-05", CustomerName: "Kunde"}, [2]int64{100, 1900})
	file, rows := export(t, datevService(t, store, nil), datevYear)
	lines := strings.Split(string(file.Data), "\r\n")
	if len(strings.Split(lines[0], ";")) != 31 || len(strings.Split(lines[1], ";")) != datevColumns || len(rows[0]) != datevColumns {
		t.Fatal("Kopf braucht 31, Überschrift und Buchung je 125 Felder")
	}
	if rows[0][fieldAccount-1] != "10000" || rows[0][8] != `""` {
		t.Fatalf("Sammelkonto oder leerer BU-Schlüssel falsch: %v", rows[0][:14])
	}
}

func TestDatevSameNameAndRenaming(t *testing.T) {
	store := newDatevStore()
	first, second := customer(), customer()
	store.add(domain.Invoice{InvoiceNumber: "RE-1", InvoiceDate: "2026-01-05", CustomerID: first, CustomerName: "Schmidt"}, [2]int64{100, 1900})
	store.add(domain.Invoice{InvoiceNumber: "RE-2", InvoiceDate: "2026-01-06", CustomerID: second, CustomerName: "Schmidt"}, [2]int64{100, 1900})
	service := datevService(t, store, nil)
	_, rows := export(t, service, datevYear)
	if rows[0][6] != "10001" || rows[1][6] != "10002" {
		t.Fatalf("gleiche Namen brauchen eigene Konten: %s %s", rows[0][6], rows[1][6])
	}
	store.add(domain.Invoice{InvoiceNumber: "RE-3", InvoiceDate: "2026-01-07", CustomerID: first, CustomerName: "Schmidt-Neu"}, [2]int64{100, 1900})
	_, rows = export(t, service, datevYear)
	if rows[0][6] != "10001" || rows[2][6] != "10001" {
		t.Fatalf("Umbenennung darf das Konto nicht ändern: %s %s", rows[0][6], rows[2][6])
	}
}

func TestDatevSKR04LongAccountsAndFiscalYear(t *testing.T) {
	store := newDatevStore()
	store.add(domain.Invoice{InvoiceNumber: "RE-1", InvoiceDate: "2026-07-01", CustomerID: customer(), CustomerName: "Kunde"}, [2]int64{100, 1900}, [2]int64{100, 700})
	store.add(domain.Invoice{InvoiceNumber: "RE-2", InvoiceDate: "2027-06-30", CustomerID: customer(), CustomerName: "US", CustomerVatID: "US-1", IsReverseCharge: true}, [2]int64{100, 0})
	service := datevService(t, store, func(req *UpdateDatevSettingsRequest) {
		req.ChartOfAccounts, req.AccountLength, req.CollectiveAccount, req.FiscalYearStartMonth = domain.ChartSKR04, 6, 1000000, 7
	})
	file, rows := export(t, service, DatevExportRequest{FromDate: "2026-07-01", ToDate: "2027-06-30"})
	if !strings.Contains(string(file.Data), `;29098;55003;20260701;6;20260701;20270630;`) || !strings.Contains(string(file.Data), `;"04";`) {
		t.Fatalf("Kopf falsch: %s", strings.SplitN(string(file.Data), "\r\n", 2)[0])
	}
	for i, want := range [][2]string{{"1000001", "440000"}, {"1000001", "430000"}, {"1000002", "433800"}} {
		if rows[i][6] != want[0] || rows[i][7] != want[1] {
			t.Errorf("Zeile %d: %s an %s, erwartet %v", i, rows[i][6], rows[i][7], want)
		}
	}
	_, err := service.Export(context.Background(), uuid.New(), DatevExportRequest{FromDate: "2026-06-30", ToDate: "2026-07-01"})
	wantError(t, err, "01.07.2025 bis 30.06.2026")
}

func TestDatevReversalOutsidePeriod(t *testing.T) {
	store := newDatevStore()
	id := customer()
	original := store.add(domain.Invoice{InvoiceNumber: "RE-2025-9", InvoiceDate: "2025-12-30", CustomerID: id, CustomerName: "Kunde"}, [2]int64{10000, 1900}, [2]int64{5000, 700})
	credit := store.add(domain.Invoice{InvoiceNumber: "GS-1", InvoiceDate: "2025-12-30", InvoiceType: domain.InvoiceTypeCreditNote, CustomerID: id, CustomerName: "Kunde"}, [2]int64{1000, 1900})
	proforma := store.add(domain.Invoice{InvoiceNumber: "PF-1", InvoiceDate: "2025-12-30", InvoiceType: domain.InvoiceTypeProforma, CustomerID: id, CustomerName: "Kunde"}, [2]int64{1000, 1900})
	store.reverse(original, "ST-1", "2026-01-02")
	store.reverse(credit, "ST-2", "2026-01-03")
	store.reverse(proforma, "ST-3", "2026-01-04")
	_, rows := export(t, datevService(t, store, nil), datevYear)
	if len(rows) != 3 {
		t.Fatalf("%d Buchungen statt 3", len(rows))
	}
	for i, want := range [][3]string{{"119,00", `"H"`, "8400"}, {"53,50", `"H"`, "8300"}, {"11,90", `"S"`, "8400"}} {
		if rows[i][0] != want[0] || rows[i][1] != want[1] || rows[i][7] != want[2] {
			t.Errorf("Storno %d falsch gebucht: %v", i, rows[i][:14])
		}
	}
	if rows[0][13] != `"Storno ST-1 zu RE-2025-9 Kunde"` {
		t.Errorf("Buchungstext: %s", rows[0][13])
	}
}

func TestDatevMissingSettingsAndPeriod(t *testing.T) {
	store, ctx := newDatevStore(), context.Background()
	service := NewDatevService(store, zerolog.Nop())
	_, err := service.Export(ctx, uuid.New(), datevYear)
	wantError(t, err, "Berater- und Mandantennummer")
	settings, err := service.GetSettings(ctx, uuid.New())
	if err != nil || settings.Configured || settings.CollectiveAccount != 10000 || settings.NextAccount != 10001 {
		t.Fatalf("Vorgaben falsch: %+v %v", settings, err)
	}
	service = datevService(t, store, nil)
	for _, tt := range []struct{ from, to, part string }{
		{"", "2026-01-31", "Von-Datum"}, {"2026-01-01", "31.01.2026", "Bis-Datum"}, {"2026-02-01", "2026-01-31", "nicht vor"},
		{"2026-01-01", "2027-01-01", "Wirtschaftsjahr"}, {"2026-01-01", "2026-01-31", "keine abgeschlossenen"},
	} {
		_, err := service.Export(ctx, uuid.New(), DatevExportRequest{FromDate: tt.from, ToDate: tt.to})
		wantError(t, err, tt.part)
	}
}

func TestDatevSettingsAreValidated(t *testing.T) {
	service := NewDatevService(newDatevStore(), zerolog.Nop())
	number := func(value int64) *int64 { return &value }
	for part, change := range map[string]func(*UpdateDatevSettingsRequest){
		"Beraternummer":    func(r *UpdateDatevSettingsRequest) { r.ConsultantNumber = 1000 },
		"Mandantennummer":  func(r *UpdateDatevSettingsRequest) { r.ClientNumber = 100_000 },
		"Wirtschaftsjahr":  func(r *UpdateDatevSettingsRequest) { r.FiscalYearStartMonth = 13 },
		"Sachkontenlänge":  func(r *UpdateDatevSettingsRequest) { r.AccountLength = 9 },
		"Kontenrahmen":     func(r *UpdateDatevSettingsRequest) { r.ChartOfAccounts = "skr49" },
		"Sammelkonto":      func(r *UpdateDatevSettingsRequest) { r.CollectiveAccount = 70000 },
		"nächste Debitore": func(r *UpdateDatevSettingsRequest) { r.NextAccount = number(9999) },
	} {
		req := datevRequest()
		change(&req)
		_, err := service.UpdateSettings(context.Background(), uuid.New(), req)
		wantError(t, err, part)
	}
}

func TestDatevManualNumbersAndLength(t *testing.T) {
	store, ctx := newDatevStore(), context.Background()
	first, second := customer(), customer()
	store.add(domain.Invoice{InvoiceNumber: "RE-1", InvoiceDate: "2026-01-05", CustomerID: first, CustomerName: "Erste"}, [2]int64{100, 1900})
	store.add(domain.Invoice{InvoiceNumber: "RE-2", InvoiceDate: "2026-01-06", CustomerID: second, CustomerName: "Zweite"}, [2]int64{100, 1900})
	service := datevService(t, store, nil)
	debtor, err := service.UpdateDebtor(ctx, uuid.New(), *first, 10001)
	if err != nil || *debtor.AccountNumber != 10001 || debtor.CustomerName != "Erste" {
		t.Fatalf("Übernahme fehlgeschlagen: %+v %v", debtor, err)
	}
	_, err = service.UpdateDebtor(ctx, uuid.New(), *second, 10001)
	wantError(t, err, "gehört bereits zu „Erste“")
	_, err = service.UpdateDebtor(ctx, uuid.New(), *second, 10000)
	wantError(t, err, "Sammelkonto")
	_, err = service.UpdateDebtor(ctx, uuid.New(), *second, 70000)
	wantError(t, err, "10000 und 69999")
	_, err = service.UpdateDebtor(ctx, uuid.New(), uuid.New(), 10005)
	wantError(t, err, "noch keine Rechnung")

	// Die automatische Vergabe überspringt die von Hand gesetzte Nummer.
	_, rows := export(t, service, datevYear)
	if rows[1][6] != "10002" {
		t.Fatalf("automatische Nummer falsch: %s", rows[1][6])
	}
	// Eine freigegebene Nummer geht nicht an einen anderen Kunden.
	if _, err := service.UpdateDebtor(ctx, uuid.New(), *second, 20000); err != nil {
		t.Fatal(err)
	}
	store.add(domain.Invoice{InvoiceNumber: "RE-3", InvoiceDate: "2026-01-07", CustomerID: customer(), CustomerName: "Dritte"}, [2]int64{100, 1900})
	_, rows = export(t, service, datevYear)
	if rows[2][6] != "10003" {
		t.Fatalf("Nummer wiederverwendet: %s", rows[2][6])
	}

	// Längere Sachkonten hängen Nullen an; zurück geht nur ohne Stellenverlust.
	req := datevRequest()
	req.AccountLength, req.CollectiveAccount = 5, 100000
	settings, err := service.UpdateSettings(ctx, uuid.New(), req)
	if err != nil || settings.NextAccount != 100040 || store.accounts[*first] != 100010 {
		t.Fatalf("Verlängern falsch: %+v %v %v", settings, store.accounts, err)
	}
	if _, err := service.UpdateDebtor(ctx, uuid.New(), *first, 100011); err != nil {
		t.Fatal(err)
	}
	_, err = service.UpdateSettings(ctx, uuid.New(), datevRequest())
	wantError(t, err, "100011")
}

func TestRevenueFor(t *testing.T) {
	invoice := func(change func(*domain.Invoice)) *domain.Invoice {
		inv := &domain.Invoice{InvoiceDate: "2026-01-01"}
		if change != nil {
			change(inv)
		}
		return inv
	}
	reverse := func(vatID string) *domain.Invoice {
		return invoice(func(i *domain.Invoice) { i.IsReverseCharge, i.CustomerVatID = true, vatID })
	}
	small := func(date string) *domain.Invoice {
		return invoice(func(i *domain.Invoice) { i.Kleinunternehmer, i.InvoiceDate = true, date })
	}
	for _, tt := range []struct {
		name         string
		inv          *domain.Invoice
		rate         int64
		skr03, skr04 int64
		vatID        string
		review       bool
	}{
		{"19 %", invoice(nil), 1900, 8400, 4400, "", false},
		{"7 %", invoice(nil), 700, 8300, 4300, "", false},
		{"0 % ohne Grund", invoice(nil), 0, 8200, 4200, "", true},
		{"unbekannter Satz", invoice(nil), 1000, 8200, 4200, "", true},
		{"Kleinunternehmer ab 2025", small("2025-01-01"), 0, 8192, 4184, "", false},
		{"Kleinunternehmer bis 2024", small("2024-12-31"), 0, 8195, 4185, "", false},
		{"§ 13b Inland", reverse("de 123456789"), 0, 8337, 4337, "", false},
		{"EU", reverse("nl 1234.56789B01"), 0, 8336, 4336, "NL123456789B01", false},
		{"Griechenland", reverse("GR123456789"), 0, 8336, 4336, "EL123456789", false},
		{"EU mit zu langer Nummer", reverse("FR1234567890123456"), 0, 8336, 4336, "", false},
		{"Drittland", reverse("CHE-123.456.789"), 0, 8338, 4338, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for chart, want := range map[string]int64{domain.ChartSKR03: tt.skr03, domain.ChartSKR04: tt.skr04} {
				got := revenueFor(tt.inv, tt.rate, chart)
				if got.account != want || got.euVatID != tt.vatID || got.review != tt.review {
					t.Errorf("%s: %+v, erwartet %d %q %v", chart, got, want, tt.vatID, tt.review)
				}
			}
		})
	}
}

func TestDatevFormatting(t *testing.T) {
	for cents, want := range map[int64]string{1: "0,01", 100: "1,00", 12345: "123,45", 15000000: "150000,00"} {
		if got := formatDatevAmount(cents); got != want {
			t.Errorf("Betrag %d: %s", cents, got)
		}
	}
	if got := formatDatevDate("2026-03-05"); got != "0503" {
		t.Errorf("Datum: %s", got)
	}
	if got := datevVoucher("RE 2026/ä.1;" + strings.Repeat("9", 40)); got != "RE_2026/__1_"+strings.Repeat("9", 24) {
		t.Errorf("Belegfeld 1: %s", got)
	}
	if got := datevText("a\r\n\tb\x00  Łuňk €", 60); got != "a b ?unk €" {
		t.Errorf("Text: %q", got)
	}
}

func TestNextDebtorAccountExhausted(t *testing.T) {
	settings := &domain.DatevSettings{AccountLength: 4, NextAccount: 69999}
	if number, err := domain.NextDebtorAccount(settings, map[int64]bool{}); err != nil || number != 69999 {
		t.Fatalf("letzte Nummer: %d %v", number, err)
	}
	if _, err := domain.NextDebtorAccount(settings, map[int64]bool{69999: true}); err != domain.ErrDebtorAccountsExhausted {
		t.Fatalf("voller Bereich: %v", err)
	}
}
