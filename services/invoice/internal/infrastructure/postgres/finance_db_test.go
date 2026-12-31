package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// testPool legt ein eigenes Schema in der Wegwerf-Datenbank an.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, schema := context.Background(), "invoice_"+uuid.NewString()[:8]
	admin, err := pgxpool.New(ctx, dsn)
	must(t, err)
	_, err = admin.Exec(ctx, `CREATE SCHEMA `+schema)
	must(t, err)
	config, err := pgxpool.ParseConfig(dsn)
	must(t, err)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	must(t, err)
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	return pool
}

func migrated(t *testing.T) *pgxpool.Pool {
	pool := testPool(t)
	must(t, database.RunMigrations(context.Background(), pool, filepath.Join("..", "..", "..", "migrations")))
	return pool
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func mustFail(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: Fehler erwartet", what)
	}
}

type company struct{ name string }

func (c *company) Current(context.Context, string) (*domain.Issuer, error) {
	return &domain.Issuer{Name: c.name, Street: "Musterweg 1", Zip: "12345", City: "Musterstadt", TaxNumber: "12/345/67890"}, nil
}

type mailer struct{}

func (mailer) Send(context.Context, string, application.Mail) error { return nil }

func date(offset int) string { return time.Now().AddDate(0, 0, offset).Format("2006-01-02") }

func draftRequest(items ...application.ItemRequest) application.CreateInvoiceRequest {
	return application.CreateInvoiceRequest{CustomerName: "Kundin Müller", CustomerEmail: "kundin@example.com", CustomerAddress: "Straße 1\n12345 Ort",
		InvoiceDate: date(-40), DueDate: date(-30), Items: items}
}

func rate(value int64) *int64 { return &value }

func line(price int64, vat int64) application.ItemRequest {
	return application.ItemRequest{Description: "Lautsprecher", Quantity: domain.Whole(1), UnitPrice: price, VatRate: rate(vat)}
}

func TestInvoiceLifecycle(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	issuer := &company{"Testfirma"}
	service := application.NewInvoiceService(store, issuer, mailer{}, zerolog.Nop())

	// Rundung je Steuersatz: 3 x 0,33 bei 19 % = 0,99 netto, 0,19 Steuer; 0,10 bei 7 % = 0,01 Steuer.
	draft, err := service.Create(ctx, tenant, draftRequest(line(33, 1900), line(33, 1900), line(33, 1900), line(10, 700)))
	must(t, err)
	if draft.InvoiceNumber != "" || draft.TotalNet != 109 || draft.TotalVat != 20 || draft.TotalGross != 129 {
		t.Fatalf("Entwurf falsch berechnet: %+v", draft)
	}
	if _, err := service.GetByID(ctx, draft.ID, uuid.New()); err == nil {
		t.Fatal("fremde Firma sieht die Rechnung")
	}
	mustFail(t, "Abschluss durch fremde Firma", func() error { _, err := service.Finalize(ctx, draft.ID, uuid.New(), ""); return err }())

	final, err := service.Finalize(ctx, draft.ID, tenant, "")
	must(t, err)
	if final.InvoiceNumber != fmt.Sprintf("RE-%d-00001", time.Now().Year()) || final.Hash == "" {
		t.Fatalf("Abschluss unvollständig: %+v", final)
	}
	before, raw, err := service.RenderPDF(ctx, draft.ID, tenant, "")
	must(t, err)
	if before.Issuer == nil || len(raw) == 0 {
		t.Fatal("Firmendaten wurden nicht festgeschrieben")
	}

	// Unveränderlichkeit im Dienst und in der Datenbank.
	name := "Anderer"
	mustFail(t, "Ändern", func() error {
		_, err := service.Update(ctx, draft.ID, tenant, application.UpdateInvoiceRequest{CustomerName: &name})
		return err
	}())
	mustFail(t, "Löschen", service.Delete(ctx, draft.ID, tenant))
	for _, sql := range []string{
		`UPDATE invoices SET total_net=1 WHERE id=$1`, `UPDATE invoices SET customer_name='x' WHERE id=$1`,
		`UPDATE invoices SET status='draft' WHERE id=$1`, `UPDATE invoices SET hash='x' WHERE id=$1`,
		`UPDATE invoices SET invoice_number='x' WHERE id=$1`, `DELETE FROM invoices WHERE id=$1`,
		`UPDATE invoice_items SET unit_price=1 WHERE invoice_id=$1`, `DELETE FROM invoice_items WHERE invoice_id=$1`,
		`INSERT INTO invoice_items (tenant_id, invoice_id, description, quantity, unit_price) SELECT tenant_id, id, 'x', 1, 1 FROM invoices WHERE id=$1`,
	} {
		_, err := store.pool.Exec(ctx, sql, draft.ID)
		mustFail(t, sql, err)
	}

	// Zahlungen, danach Storno mit exakt negierten Beträgen.
	_, err = service.AddPayment(ctx, draft.ID, tenant, application.AddPaymentRequest{Amount: 29})
	must(t, err)
	_, err = service.AddPayment(ctx, draft.ID, tenant, application.AddPaymentRequest{Amount: 101})
	mustFail(t, "Überzahlung", err)
	_, err = service.AddPayment(ctx, draft.ID, tenant, application.AddPaymentRequest{Amount: -5})
	mustFail(t, "negative Zahlung", err)
	reversal, err := service.CreateReversal(ctx, draft.ID, tenant, "Fehler", "")
	must(t, err)
	if reversal.TotalNet != -109 || reversal.TotalVat != -20 || reversal.TotalGross != -129 || reversal.PreviousHash != final.Hash {
		t.Fatalf("Storno falsch: %+v", reversal)
	}
	_, err = service.CreateReversal(ctx, draft.ID, tenant, "nochmal", "")
	mustFail(t, "zweites Storno", err)
	original, err := service.GetByID(ctx, draft.ID, tenant)
	must(t, err)
	if original.Status != domain.StatusCancelled || original.ReversalInvoiceID == nil || *original.ReversalInvoiceID != reversal.ID {
		t.Fatalf("Original nicht storniert: %+v", original)
	}

	stats, err := service.Stats(ctx, tenant, domain.StatsFilter{From: date(-60), To: date(0)})
	must(t, err)
	if stats.InvoicedNet != 0 || stats.InvoicedGross != 0 || stats.Received != 29 || stats.OpenAmount != 0 {
		t.Fatalf("Auswertung falsch: %+v", stats)
	}
	foreign, err := service.Stats(ctx, uuid.New(), domain.StatsFilter{From: date(-60), To: date(0)})
	must(t, err)
	if foreign.Received != 0 {
		t.Fatal("Auswertung enthält Daten einer anderen Firma")
	}
}

func TestNumbersHaveNoGapsUnderConcurrency(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	service := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	const count = 12
	ids := make([]uuid.UUID, count)
	for i := range ids {
		draft, err := service.Create(ctx, tenant, draftRequest(line(1000, 1900)))
		must(t, err)
		ids[i] = draft.ID
		// Dazwischen gelöschte Entwürfe dürfen keine Nummer verbrauchen.
		discarded, err := service.Create(ctx, tenant, draftRequest(line(1000, 1900)))
		must(t, err)
		must(t, service.Delete(ctx, discarded.ID, tenant))
	}
	var group sync.WaitGroup
	errs := make([]error, count*2)
	for i := range errs { // jede Rechnung doppelt abschließen
		group.Add(1)
		go func() {
			defer group.Done()
			_, errs[i] = service.Finalize(ctx, ids[i%count], tenant, "")
		}()
	}
	group.Wait()
	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != count {
		t.Fatalf("%d Abschlüsse statt %d: %v", succeeded, count, errs)
	}
	rows, err := store.pool.Query(ctx, `SELECT invoice_number, hash, COALESCE(previous_hash,'') FROM invoices WHERE tenant_id=$1 ORDER BY finalized_at`, tenant)
	must(t, err)
	defer rows.Close()
	previous, index := "", 0
	for rows.Next() {
		var number, hash, prior string
		must(t, rows.Scan(&number, &hash, &prior))
		index++
		if number != fmt.Sprintf("RE-%d-%05d", time.Now().Year(), index) || prior != previous {
			t.Fatalf("Kette unterbrochen bei %d: %s", index, number)
		}
		previous = hash
	}
	if index != count {
		t.Fatalf("%d Nummern statt %d", index, count)
	}
}

func TestShopOrderGetsOneQuote(t *testing.T) {
	ctx, store, tenant, order := context.Background(), NewStore(migrated(t)), uuid.New(), uuid.New()
	service := application.NewQuoteService(store, &company{"Testfirma"}, mailer{}, "", zerolog.Nop())
	req := application.CreateQuoteRequest{CustomerName: "Kundin", ShopOrderID: &order, Items: []application.ItemRequest{line(10000, 1900)}}
	quotes, errs := make([]*domain.Quote, 8), make([]error, 8)
	var group sync.WaitGroup
	for i := range quotes {
		group.Go(func() { quotes[i], errs[i] = service.Create(ctx, tenant, req) })
	}
	group.Wait()
	must(t, errors.Join(errs...))
	for _, quote := range quotes {
		if quote.ID != quotes[0].ID || quote.TotalNet != 10000 {
			t.Fatalf("zweites Angebot %+v", quote)
		}
	}
	foreign, err := service.Create(ctx, uuid.New(), req)
	must(t, err)
	if foreign.ID == quotes[0].ID {
		t.Fatal("Angebot einer fremden Firma geliefert")
	}
	must(t, service.Delete(ctx, quotes[0].ID, tenant))
	again, err := service.Create(ctx, tenant, req)
	must(t, err)
	if again.ID == quotes[0].ID {
		t.Fatal("gelöschtes Angebot geliefert")
	}
}

func TestQuoteAcceptedOnceAndConverted(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	service := application.NewQuoteService(store, &company{"Testfirma"}, mailer{}, "https://app.example", zerolog.Nop())
	quote, err := service.Create(ctx, tenant, application.CreateQuoteRequest{CustomerName: "Kundin", CustomerEmail: "kundin@example.com", Notes: "intern",
		DiscountPct: 1000, Items: []application.ItemRequest{line(10000, 1900), line(5000, 700)}})
	must(t, err)
	if quote.TotalNet != 13500 || quote.TotalVat != 1710+315 {
		t.Fatalf("Angebot falsch berechnet: %+v", quote)
	}
	if _, err := service.GetByID(ctx, quote.ID, uuid.New()); err == nil {
		t.Fatal("fremde Firma sieht das Angebot")
	}
	share, err := service.Share(ctx, quote.ID, tenant, "")
	must(t, err)
	again, err := service.Share(ctx, quote.ID, tenant, "")
	must(t, err)
	if len(share.Token) != 43 || share.Token != again.Token {
		t.Fatalf("Kundenlink nicht stabil: %+v %+v", share, again)
	}
	var group sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		group.Add(1)
		go func() {
			defer group.Done()
			answer := domain.QuoteStatusAccepted
			if i%2 == 1 {
				answer = domain.QuoteStatusDeclined
			}
			_, errs[i] = service.RespondViaPortal(ctx, share.Token, answer, "")
		}()
	}
	group.Wait()
	accepted := 0
	for _, err := range errs {
		if err == nil {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("%d Antworten gespeichert statt 1: %v", accepted, errs)
	}
	_, err = store.pool.Exec(ctx, `UPDATE quotes SET status='accepted' WHERE id=$1`, quote.ID)
	must(t, err)
	invoice, err := service.ConvertToInvoice(ctx, quote.ID, tenant, "2026-05-03")
	must(t, err)
	saved, err := store.Repos().Invoices.GetByID(ctx, invoice.ID, tenant)
	must(t, err)
	if saved.PerformanceDate != "2026-05-03" {
		t.Fatalf("Leistungsdatum: %q", saved.PerformanceDate)
	}
	if invoice.TotalGross != quote.TotalGross || invoice.Status != domain.StatusDraft {
		t.Fatalf("Rechnung weicht vom Angebot ab: %+v", invoice)
	}
	_, err = service.ConvertToInvoice(ctx, quote.ID, tenant, "2026-05-03")
	mustFail(t, "zweite Umwandlung", err)
	// Ein gelöschter Entwurf gibt das Angebot wieder frei.
	invoices := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	must(t, invoices.Delete(ctx, invoice.ID, tenant))
	_, err = service.ConvertToInvoice(ctx, quote.ID, tenant, "2026-05-03")
	must(t, err)
}

func TestBankingAndDunning(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	invoices := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	banking := application.NewBankingService(store, zerolog.Nop())
	dunning := application.NewDunningService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	draft, err := invoices.Create(ctx, tenant, draftRequest(line(10000, 1900)))
	must(t, err)
	inv, err := invoices.Finalize(ctx, draft.ID, tenant, "")
	must(t, err)

	run, err := dunning.RunDunningCheck(ctx, tenant, "")
	must(t, err)
	repeat, err := dunning.RunDunningCheck(ctx, tenant, "")
	must(t, err)
	if len(run) != 1 || run[0].Level != domain.DunningLevelReminder || len(repeat) != 0 {
		t.Fatalf("Mahnlauf falsch: %d dann %d", len(run), len(repeat))
	}
	_, err = dunning.SendEntry(ctx, run[0].ID, uuid.New(), domain.DeliveryManual, "")
	mustFail(t, "Mahnung einer fremden Firma", err)
	_, err = dunning.SendEntry(ctx, run[0].ID, tenant, domain.DeliveryEmail, "")
	must(t, err)
	_, err = dunning.SendEntry(ctx, run[0].ID, tenant, domain.DeliveryEmail, "")
	mustFail(t, "doppelter Versand", err)
	days := 3
	_, err = dunning.UpdateConfig(ctx, tenant, application.UpdateDunningConfigRequest{ReminderDays: &days})
	must(t, err)
	config, err := dunning.GetConfig(ctx, tenant)
	must(t, err)
	if config.ReminderDays != 3 || config.Dunning1Days != 14 {
		t.Fatalf("Mahneinstellungen nicht gespeichert: %+v", config)
	}

	csv := fmt.Sprintf("Buchungstag;Betrag;Verwendungszweck;Auftraggeber\n%s;119,00;Rechnung %s;Kundin Müller\n%s;119,00;Rechnung %s;Kundin Müller\n", date(-1), inv.InvoiceNumber, date(-1), inv.InvoiceNumber)
	first, err := banking.ImportStatement(ctx, tenant, []byte(csv), false)
	must(t, err)
	second, err := banking.ImportStatement(ctx, tenant, []byte(csv), false)
	must(t, err)
	if first.Imported != 2 || second.Imported != 0 || second.Duplicates != 2 {
		t.Fatalf("Import falsch: %+v / %+v", first, second)
	}
	matched, err := banking.AutoMatch(ctx, tenant)
	must(t, err)
	if matched != 1 {
		t.Fatalf("%d Vorschläge statt 1", matched)
	}
	request := application.ConfirmMatchRequest{TransactionID: first.Transactions[0].ID, InvoiceID: inv.ID}
	_, err = banking.ConfirmMatch(ctx, uuid.New(), request)
	mustFail(t, "Buchung einer fremden Firma", err)
	var group sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		group.Add(1)
		go func() { defer group.Done(); _, errs[i] = banking.ConfirmMatch(ctx, tenant, request) }()
	}
	group.Wait()
	booked := 0
	for _, err := range errs {
		if err == nil {
			booked++
		}
	}
	paid, err := invoices.GetByID(ctx, inv.ID, tenant)
	must(t, err)
	if booked != 1 || paid.Status != domain.StatusPaid || paid.AmountPaid != 11900 {
		t.Fatalf("Zahlung %d-mal gebucht: %+v", booked, paid)
	}

	// Korrektur nur durch genau eine Gegenbuchung; die Bankbuchung wird wieder frei.
	payments, err := invoices.ListPayments(ctx, inv.ID, tenant)
	must(t, err)
	for _, sql := range []string{`UPDATE payments SET amount=1 WHERE id=$1`, `DELETE FROM payments WHERE id=$1`} {
		_, err := store.pool.Exec(ctx, sql, payments[0].ID)
		mustFail(t, sql, err)
	}
	for _, sql := range []string{`UPDATE bank_transactions SET amount=1 WHERE id=$1`, `DELETE FROM bank_transactions WHERE id=$1`} {
		_, err := store.pool.Exec(ctx, sql, first.Transactions[0].ID)
		mustFail(t, sql, err)
	}
	_, err = invoices.ReversePayment(ctx, inv.ID, payments[0].ID, uuid.New(), "falsch", "")
	mustFail(t, "Zahlungsstorno durch fremde Firma", err)
	_, err = invoices.ReversePayment(ctx, inv.ID, payments[0].ID, tenant, " ", "")
	mustFail(t, "Zahlungsstorno ohne Grund", err)
	for i := range errs {
		group.Add(1)
		go func() {
			defer group.Done()
			_, errs[i] = invoices.ReversePayment(ctx, inv.ID, payments[0].ID, tenant, "Falsche Rechnung", "")
		}()
	}
	group.Wait()
	reversed := 0
	for _, err := range errs {
		if err == nil {
			reversed++
		}
	}
	paid, err = invoices.GetByID(ctx, inv.ID, tenant)
	must(t, err)
	payments, err = invoices.ListPayments(ctx, inv.ID, tenant)
	must(t, err)
	if reversed != 1 || paid.AmountPaid != 0 || !paid.IsOpen() || len(payments) != 2 || !payments[0].Reversed || payments[1].Amount != -11900 || *payments[1].ReversesPaymentID != payments[0].ID {
		t.Fatalf("%d Gegenbuchungen, Rechnung %+v, Zahlungen %+v", reversed, paid, payments)
	}
	_, err = invoices.ReversePayment(ctx, inv.ID, payments[1].ID, tenant, "zurück", "")
	mustFail(t, "Gegenbuchung stornieren", err)
	_, err = banking.ConfirmMatch(ctx, tenant, request)
	must(t, err)

	// Nach dem Rechnungsstorno ist die Gegenbuchung die Rückzahlung; die Rechnung bleibt storniert.
	_, err = invoices.CreateReversal(ctx, inv.ID, tenant, "Fehler", "")
	must(t, err)
	payments, err = invoices.ListPayments(ctx, inv.ID, tenant)
	must(t, err)
	_, err = invoices.ReversePayment(ctx, inv.ID, payments[2].ID, tenant, "Zurücküberwiesen", date(1))
	mustFail(t, "Rückzahlung in der Zukunft", err)
	_, err = invoices.ReversePayment(ctx, inv.ID, payments[2].ID, tenant, "Zurücküberwiesen", date(-2))
	mustFail(t, "Rückzahlung vor der Zahlung", err)
	_, err = invoices.ReversePayment(ctx, inv.ID, payments[2].ID, tenant, "Zurücküberwiesen", "")
	must(t, err)
	paid, err = invoices.GetByID(ctx, inv.ID, tenant)
	must(t, err)
	booking, err := store.Repos().Bank.GetForUpdate(ctx, request.TransactionID, tenant)
	must(t, err)
	if paid.Status != domain.StatusCancelled || paid.AmountPaid != 0 || booking.MatchConfidence != domain.MatchConfirmed {
		t.Fatalf("Rückzahlung falsch: %+v %+v", paid, booking)
	}

	// Die Korrektur gilt am Tag der falschen Zahlung, die Rückzahlung erst heute.
	wrongDay, err := invoices.PaymentsByPeriod(ctx, tenant, date(-1), date(-1))
	must(t, err)
	today, err := invoices.PaymentsByPeriod(ctx, tenant, date(0), date(0))
	must(t, err)
	foreign, err := invoices.PaymentsByPeriod(ctx, uuid.New(), date(-1), date(0))
	must(t, err)
	var sum int64
	for _, entry := range wrongDay {
		sum += entry.Amount
	}
	if len(wrongDay) != 3 || sum != 11900 || len(today) != 1 || today[0].Amount != -11900 || len(foreign) != 0 || wrongDay[0].InvoiceNumber != inv.InvoiceNumber || wrongDay[0].CustomerName == "" {
		t.Fatalf("Jahresliste: %+v / %+v / %d fremde", wrongDay, today, len(foreign))
	}
}

// The article decides about the items of the project, so it must survive saving
// and reading; an invoice has no use for it.
func TestQuoteLinesKeepSectionAndOrder(t *testing.T) {
	ctx, tenant, store := context.Background(), uuid.New(), NewStore(migrated(t))
	design := application.NewDesigner(store, &details{}, zerolog.Nop())
	quotes := application.NewQuoteService(store, &company{"Testfirma"}, mailer{}, "", zerolog.Nop()).WithDesign(design)
	entry := func(name, section, category string) application.ItemRequest {
		item := line(3000, 1900)
		item.Description, item.Section, item.Category = name, section, category
		return item
	}
	first := entry("Box", domain.SectionRental, " Ton ")
	first.Contents, first.Duration, first.DurationUnit, first.DurationRate = "2 × Kabel\r\n1 × Stativ ", domain.Whole(3), "Tage", 1000
	device := uuid.New()
	first.EquipmentID = &device
	q, err := quotes.Create(ctx, tenant, application.CreateQuoteRequest{CustomerName: "Kundin", Items: []application.ItemRequest{
		first, entry("Techniker", domain.SectionStaff, "zählt nicht"), entry("Lampe", domain.SectionRental, "Licht"), entry("Tape", domain.SectionConsumable, ""), entry("Pult", domain.SectionRental, "Ton"),
	}})
	must(t, err)
	items, err := quotes.ListItems(ctx, q.ID, tenant)
	must(t, err)
	order := ""
	for _, item := range items {
		order += item.Description + "/" + item.Category + " "
	}
	if order != "Box/Ton Pult/Ton Lampe/Licht Tape/ Techniker/ " {
		t.Errorf("Reihenfolge %q", order)
	}
	if box := items[0]; box.Contents != "2 × Kabel\n1 × Stativ" || box.Duration != domain.Whole(3) || box.DurationUnit != "Tage" || box.DurationRate != 1000 {
		t.Errorf("Angaben verloren: %+v", box.Usage)
	}
	for what, change := range map[string]func(*application.ItemRequest){
		"unbekannter Abschnitt": func(item *application.ItemRequest) { item.Section = "alles" },
		"zu lange Kategorie":    func(item *application.ItemRequest) { item.Category = strings.Repeat("x", 101) },
		"zu langer Inhalt":      func(item *application.ItemRequest) { item.Contents = strings.Repeat("x", 5001) },
		"falscher Tagespreis":   func(item *application.ItemRequest) { item.DurationRate = 999 },
	} {
		wrong := first
		change(&wrong)
		_, err := quotes.AddItem(ctx, q.ID, tenant, wrong)
		mustFail(t, what, err)
	}

	_, err = quotes.Share(ctx, q.ID, tenant, "")
	must(t, err)
	snapshot, err := store.Repos().Layouts.Frozen(ctx, tenant, q.ID)
	must(t, err)
	if known := snapshot.Context; known.WeightGrams != 12500 || known.VolumeLitres != 90 || known.WeightComplete {
		t.Errorf("Gewicht: %+v", known) // zwei Mietgeräte ohne Verknüpfung: „mindestens“
	}
}

func TestQuotePositionKeepsItsArticle(t *testing.T) {
	ctx, tenant := context.Background(), uuid.New()
	quotes := application.NewQuoteService(NewStore(migrated(t)), &company{"Testfirma"}, mailer{}, "", zerolog.Nop())
	article := &domain.ArticleRef{Kind: domain.ArticleType, ID: uuid.New()}
	item := line(10000, 1900)
	item.Article = article
	q, err := quotes.Create(ctx, tenant, application.CreateQuoteRequest{CustomerName: "Kundin", Items: []application.ItemRequest{item, line(500, 1900)}})
	if err != nil {
		t.Fatal(err)
	}
	items, err := quotes.ListItems(ctx, q.ID, tenant)
	if err != nil || len(items) != 2 || items[0].Article == nil || *items[0].Article != *article || items[1].Article != nil {
		t.Fatalf("Artikel: %+v %v", items, err)
	}
	item.Article = &domain.ArticleRef{Kind: "alles", ID: uuid.New()}
	if _, err := quotes.AddItem(ctx, q.ID, tenant, item); err == nil {
		t.Fatal("unbekannte Art angenommen")
	}
	item.Article, item.Quantity = article, domain.QuantityFromThousandths(1500)
	if _, err := quotes.AddItem(ctx, q.ID, tenant, item); err == nil {
		t.Fatal("halbes Gerät angenommen")
	}
}
