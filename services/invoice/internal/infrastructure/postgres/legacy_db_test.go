package postgres

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// TestMigrationKeepsLegacyData spielt 001 bis 009 ein, legt Altdaten an und
// prüft danach Migration 010.
func TestMigrationKeepsLegacyData(t *testing.T) {
	ctx, pool := context.Background(), testPool(t)
	source, partial := filepath.Join("..", "..", "..", "migrations"), t.TempDir()
	files, err := filepath.Glob(filepath.Join(source, "00*.sql"))
	must(t, err)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		must(t, err)
		must(t, os.WriteFile(filepath.Join(partial, filepath.Base(file)), raw, 0o600))
	}
	must(t, database.RunMigrations(ctx, pool, partial))
	tenant, sent, draft, quote := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO invoices (id, tenant_id, invoice_number, invoice_type, status, customer_name, invoice_date, due_date, vat_rate, total_net, total_vat, total_gross, hash, finalized_at)
			VALUES ($1,$2,'RE-2025-00007','invoice','sent','Altkunde','2025-01-10','2025-01-24',1900,99,18,117,'alt','2025-01-10T10:00:00Z')`, []any{sent, tenant}},
		{`INSERT INTO invoices (id, tenant_id, invoice_number, invoice_type, status, customer_name, customer_address, invoice_date, vat_rate)
			VALUES ($1,$2,'RE-2025-00008','invoice','draft','Altkunde',E'Abt. 1\nHalle 2\nAlter Weg 3\n12345 Bad Ort\n','2025-01-10',700)`, []any{draft, tenant}},
		{`INSERT INTO invoice_items (tenant_id, invoice_id, description, quantity, unit_price) VALUES ($1,$2,'Altposition',1,99)`, []any{tenant, sent}},
		{`INSERT INTO quotes (id, tenant_id, quote_number, status, customer_name, quote_date, vat_rate, discount_pct) VALUES ($1,$2,'AN-2025-00001','draft','Altkunde','2025-01-01',1900,10)`, []any{quote, tenant}},
		{`INSERT INTO quote_items (tenant_id, quote_id, description, quantity, unit_price, discount_pct) VALUES ($1,$2,'Altposition',1,1000,5)`, []any{tenant, quote}},
		{`INSERT INTO dunning_entries (tenant_id, invoice_id, level, sent_at, status) VALUES ($1,$2,'reminder',NOW(),'pending'), ($1,$2,'reminder',NOW(),'pending')`, []any{tenant, sent}},
		{`INSERT INTO bank_transactions (tenant_id, booking_date, amount, currency, reference) VALUES ($1,'2025-01-20',117,'EUR','Zahlung'), ($1,'2025-01-20',117,'EUR','Zahlung')`, []any{tenant}},
	} {
		_, err := pool.Exec(ctx, statement.sql, statement.args...)
		must(t, err)
	}

	must(t, database.RunMigrations(ctx, pool, source))
	must(t, database.RunMigrations(ctx, pool, source)) // zweiter Start ändert nichts

	store := NewStore(pool)
	repos := store.Repos()
	inv, err := repos.Invoices.GetByID(ctx, sent, tenant)
	must(t, err)
	if inv.InvoiceNumber != "RE-2025-00007" || inv.TotalGross != 117 || inv.Hash != "alt" {
		t.Fatalf("Altrechnung verändert: %+v", inv)
	}
	items, err := repos.Items.ListByInvoice(ctx, sent, tenant)
	must(t, err)
	groups := domain.InvoiceVatGroups(inv, items)
	if len(groups) != 1 || groups[0].Rate != 1900 || groups[0].Vat != 18 {
		t.Fatalf("Altbeträge müssen erhalten bleiben: %+v", groups)
	}
	_, err = pool.Exec(ctx, `UPDATE invoices SET total_net=1 WHERE id=$1`, sent)
	mustFail(t, "Altrechnung ändern", err)
	// Migration 012 teilt eindeutige Anschriften in Entwürfen auf.
	oldDraft, err := repos.Invoices.GetByID(ctx, draft, tenant)
	must(t, err)
	if got := oldDraft.EInvoiceData; got.CustomerAddressExtra != "Abt. 1, Halle 2" || got.CustomerStreet != "Alter Weg 3" || got.CustomerZip != "12345" ||
		got.CustomerCity != "Bad Ort" || got.CustomerCountry != "DE" || got.EInvoiceFormat != "" || got.PaymentMeansCode != "58" {
		t.Fatalf("Anschrift nicht aufgeteilt: %+v", got)
	}
	quoteItems, err := repos.QuoteItems.ListByQuote(ctx, quote, tenant)
	must(t, err)
	if quoteItems[0].DiscountPct != 500 || quoteItems[0].VatRate != 1900 {
		t.Fatalf("Angebotsrabatt falsch umgerechnet: %+v", quoteItems[0])
	}
	entries, err := repos.Dunning.ListByInvoice(ctx, sent, tenant)
	must(t, err)
	if len(entries) != 2 || entries[0].Status == entries[1].Status {
		t.Fatalf("doppelte Mahnung nicht bereinigt: %+v %+v", entries[0], entries[1])
	}
	// Derselbe Kontoauszug darf nach der Umstellung nicht noch einmal ankommen.
	result, err := application.NewBankingService(store, zerolog.Nop()).ImportStatement(ctx, tenant,
		[]byte("Buchungstag;Betrag;Verwendungszweck\n"+strings.Repeat("20.01.2025;1,17;Zahlung\n", 2)), false)
	must(t, err)
	if result.Duplicates != 2 {
		t.Fatalf("Altbuchungen nicht erkannt: %+v", result)
	}
	// Ein alter Entwurf behält beim Abschluss seine vergebene Nummer.
	service := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	_, err = service.AddItem(ctx, draft, tenant, application.ItemRequest{Description: "Neu", Quantity: domain.Whole(1), UnitPrice: 100})
	must(t, err)
	final, err := service.Finalize(ctx, draft, tenant, "")
	must(t, err)
	if final.InvoiceNumber != "RE-2025-00008" || final.TotalVat != 7 || final.PreviousHash != "alt" {
		t.Fatalf("alter Entwurf falsch abgeschlossen: %+v", final)
	}
}
