package postgres

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type discountCase struct {
	t        *testing.T
	ctx      context.Context
	store    *Store
	tenant   uuid.UUID
	invoices *application.InvoiceService
	datev    *application.DatevService
}

func newDiscountCase(t *testing.T) *discountCase {
	t.Helper()
	c := &discountCase{t: t, ctx: context.Background(), store: NewStore(migrated(t)), tenant: uuid.New()}
	c.invoices = application.NewInvoiceService(c.store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	c.datev = application.NewDatevService(c.store, zerolog.Nop())
	_, err := c.datev.UpdateSettings(c.ctx, c.tenant, datevSettings())
	must(t, err)
	return c
}

// invoice stellt eine Rechnung mit 2 % Skonto innerhalb von 14 Tagen.
func (c *discountCase) invoice(items ...application.ItemRequest) *domain.Invoice {
	c.t.Helper()
	req := draftRequest(items...)
	req.InvoiceDate, req.DueDate, req.CashDiscount = application.Today(), date(30), domain.CashDiscount{CashDiscountPct: 200, CashDiscountDays: 14}
	draft, err := c.invoices.Create(c.ctx, c.tenant, req)
	must(c.t, err)
	inv, err := c.invoices.Finalize(c.ctx, draft.ID, c.tenant, "")
	must(c.t, err)
	return c.read(inv.ID)
}

func (c *discountCase) read(id uuid.UUID) *domain.Invoice {
	c.t.Helper()
	inv, err := c.invoices.GetByID(c.ctx, id, c.tenant)
	must(c.t, err)
	return inv
}

func (c *discountCase) pay(id uuid.UUID, amount, discount int64) (*domain.Payment, error) {
	return c.invoices.AddPayment(c.ctx, id, c.tenant, application.AddPaymentRequest{Amount: amount, Discount: discount})
}

func (c *discountCase) export() string {
	c.t.Helper()
	file, err := c.datev.Export(c.ctx, c.tenant, today())
	must(c.t, err)
	return bookings(file)
}

func (c *discountCase) stats() *domain.InvoiceStats {
	c.t.Helper()
	stats, err := c.invoices.Stats(c.ctx, c.tenant, domain.StatsFilter{From: application.Today(), To: application.Today()})
	must(c.t, err)
	return stats
}

func TestCashDiscountSettlesInvoice(t *testing.T) {
	c := newDiscountCase(t)
	inv := c.invoice(line(100_00, 1900), line(100_00, 700)) // brutto 226,00, Skonto 4,52
	if inv.CashDiscountPct != 200 || inv.CashDiscountDays != 14 || inv.CashDiscountAmount() != 452 {
		t.Fatalf("Skonto nicht gespeichert: %+v", inv.CashDiscount)
	}
	for name, try := range map[string][2]int64{"zu viel Skonto": {220_00, 6_00}, "Rest bleibt offen": {200_00, 4_52}, "negativ": {226_00, -1}} {
		_, err := c.pay(inv.ID, try[0], try[1])
		mustFail(t, name, err)
	}
	payment, err := c.pay(inv.ID, 221_48, 4_52)
	must(t, err)
	// 2,38 mit 19 % und 2,14 mit 7 %: Umsatzsteuer 0,38 und 0,14.
	if payment.DiscountVat != 52 {
		t.Fatalf("Umsatzsteuer im Skonto: %d", payment.DiscountVat)
	}
	inv = c.read(inv.ID)
	if inv.Status != domain.StatusPaid || inv.Remaining() != 0 || inv.AmountDiscounted != 452 || inv.AmountPaid != 221_48 {
		t.Fatalf("nach Zahlung: %+v", inv)
	}
	stats := c.stats()
	if stats.DiscountNet != 400 || stats.DiscountVat != 52 || stats.OpenAmount != 0 || stats.Received != 221_48 {
		t.Fatalf("Auswertung: %+v", stats)
	}
	rows := c.export()
	for _, want := range []string{`2,38;"H";"";;;"";10000;8736`, `2,14;"H";"";;;"";10000;8731`, "Skonto zu " + inv.InvoiceNumber} {
		if !strings.Contains(rows, want) {
			t.Fatalf("Buchung %q fehlt:\n%s", want, rows)
		}
	}
	// Eine Gutschrift darf den schon gewährten Nachlass nicht noch einmal erstatten.
	credit, err := c.invoices.CreateCreditNote(c.ctx, inv.ID, c.tenant)
	must(t, err)
	if credit.TotalGross != 226_00-452 || credit.TotalVat != 26_00-52 || credit.Offered() {
		t.Fatalf("Gutschrift über %d (USt. %d)", credit.TotalGross, credit.TotalVat)
	}
	must(t, c.invoices.Delete(c.ctx, credit.ID, c.tenant))

	_, err = c.invoices.ReversePayment(c.ctx, inv.ID, payment.ID, c.tenant, "Falsche Rechnung", "")
	must(t, err)
	inv = c.read(inv.ID)
	if inv.AmountDiscounted != 0 || inv.Remaining() != 226_00 || inv.CashDiscountAmount() != 452 {
		t.Fatalf("nach Storno der Zahlung: %+v", inv)
	}
	if stats := c.stats(); stats.DiscountNet != 0 || stats.DiscountVat != 0 || stats.OpenAmount != 226_00 {
		t.Fatalf("Auswertung nach Storno: %+v", stats)
	}
	if rows := c.export(); !strings.Contains(rows, `2,38;"S";"";;;"";10000;8736`) || !strings.Contains(rows, "Storno Skonto zu "+inv.InvoiceNumber) {
		t.Fatalf("Rücknahme fehlt:\n%s", rows)
	}
}

func TestCashDiscountNeedsAgreement(t *testing.T) {
	c := newDiscountCase(t)
	plain := finalized(t, c.invoices, c.tenant, "Kunde", nil, "", line(100_00, 1900))
	_, err := c.pay(plain.ID, 117_00, 2_00)
	mustFail(t, "Skonto ohne Vereinbarung", err)
	inv := c.invoice(line(100_00, 1900))
	_, err = c.store.pool.Exec(c.ctx, `UPDATE invoices SET cash_discount_pct=300 WHERE id=$1`, inv.ID)
	mustFail(t, "Skonto nach dem Abschluss geändert", err)
}

func TestBankMatchGrantsCashDiscount(t *testing.T) {
	c := newDiscountCase(t)
	banking := application.NewBankingService(c.store, zerolog.Nop())
	confirm := func(day string, accept bool) (*domain.Invoice, *application.ConfirmMatchResult) {
		t.Helper()
		inv := c.invoice(line(100_00, 1900))
		tx := &domain.BankTransaction{ID: uuid.New(), TenantID: c.tenant, BookingDate: day, ValueDate: day, Amount: 116_62, Currency: "EUR",
			Reference: "Rechnung " + inv.InvoiceNumber, CounterpartyName: "Kundin Müller", MatchConfidence: "none", ImportSource: "csv", Fingerprint: uuid.NewString()}
		_, err := c.store.Repos().Bank.Create(c.ctx, tx)
		must(t, err)
		matched, err := banking.AutoMatch(c.ctx, c.tenant)
		must(t, err)
		suggested, err := c.store.Repos().Bank.GetForUpdate(c.ctx, tx.ID, c.tenant)
		must(t, err)
		if matched == 0 || suggested.MatchConfidence != "high" {
			t.Fatalf("Vorschlag: %d, %s", matched, suggested.MatchConfidence)
		}
		result, err := banking.ConfirmMatch(c.ctx, c.tenant, application.ConfirmMatchRequest{TransactionID: tx.ID, InvoiceID: inv.ID, AcceptDiscount: accept})
		must(t, err)
		return c.read(inv.ID), result
	}
	inv, result := confirm(application.Today(), false)
	if result.Discount != 238 || inv.Status != domain.StatusPaid || inv.AmountDiscounted != 238 {
		t.Fatalf("Skonto nicht gewährt: %+v %+v", result, inv)
	}
	// Rechnung von vor 20 Tagen: Ohne Zustimmung bleibt der Abzug offen.
	req := draftRequest(line(100_00, 1900))
	req.InvoiceDate, req.DueDate, req.CashDiscount = date(-20), date(10), domain.CashDiscount{CashDiscountPct: 200, CashDiscountDays: 14}
	for _, accept := range []bool{false, true} {
		draft, err := c.invoices.Create(c.ctx, c.tenant, req)
		must(t, err)
		late, err := c.invoices.Finalize(c.ctx, draft.ID, c.tenant, "")
		must(t, err)
		tx := &domain.BankTransaction{ID: uuid.New(), TenantID: c.tenant, BookingDate: application.Today(), ValueDate: application.Today(), Amount: 116_62, Currency: "EUR",
			Reference: "zu spät", MatchConfidence: "none", ImportSource: "csv", Fingerprint: uuid.NewString()}
		_, err = c.store.Repos().Bank.Create(c.ctx, tx)
		must(t, err)
		_, err = banking.ConfirmMatch(c.ctx, c.tenant, application.ConfirmMatchRequest{TransactionID: tx.ID, InvoiceID: late.ID, AcceptDiscount: accept})
		must(t, err)
		want := map[bool]int64{false: 238, true: 0}[accept]
		if got := c.read(late.ID).Remaining(); got != want {
			t.Fatalf("Zustimmung %v: offen %d statt %d", accept, got, want)
		}
	}
}

func TestQuoteCarriesCashDiscount(t *testing.T) {
	c := newDiscountCase(t)
	quotes := application.NewQuoteService(c.store, &company{"Testfirma"}, mailer{}, "", zerolog.Nop())
	days := 30
	q, err := quotes.Create(c.ctx, c.tenant, application.CreateQuoteRequest{CustomerName: "Kunde", PaymentTermsDays: &days,
		CashDiscount: domain.CashDiscount{CashDiscountPct: 300, CashDiscountDays: 7}, Items: []application.ItemRequest{line(100_00, 1900)}})
	must(t, err)
	tooLong := 31
	_, err = quotes.Update(c.ctx, q.ID, c.tenant, application.UpdateQuoteRequest{CashDiscountUpdate: application.CashDiscountUpdate{CashDiscountDays: &tooLong}})
	mustFail(t, "Skontofrist länger als das Zahlungsziel", err)
	for _, status := range []string{domain.QuoteStatusSent, domain.QuoteStatusAccepted} {
		_, err = quotes.UpdateStatus(c.ctx, q.ID, c.tenant, status)
		must(t, err)
	}
	inv, err := quotes.ConvertToInvoice(c.ctx, q.ID, c.tenant, "")
	must(t, err)
	if got := c.read(inv.ID).CashDiscount; got != (domain.CashDiscount{CashDiscountPct: 300, CashDiscountDays: 7}) {
		t.Fatalf("Skonto auf der Rechnung: %+v", got)
	}
}
