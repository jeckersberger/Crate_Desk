package postgres

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// TestDecimalMigrationKeepsFinalizedInvoices spielt 014 auf einen gefüllten Bestand ein.
func TestDecimalMigrationKeepsFinalizedInvoices(t *testing.T) {
	ctx, pool, tenant := context.Background(), testPool(t), uuid.New()
	source, before := filepath.Join("..", "..", "..", "migrations"), t.TempDir()
	files, err := filepath.Glob(filepath.Join(source, "0*.sql"))
	must(t, err)
	for _, file := range files {
		if filepath.Base(file) >= "014" {
			continue
		}
		raw, err := os.ReadFile(file)
		must(t, err)
		must(t, os.WriteFile(filepath.Join(before, filepath.Base(file)), raw, 0o600))
	}
	must(t, database.RunMigrations(ctx, pool, before))
	invoice, quote := uuid.New(), uuid.New()
	for _, statement := range []string{
		`INSERT INTO invoices (id, tenant_id, invoice_type, status, customer_name, invoice_date, vat_rate, total_net, total_vat, total_gross) VALUES ($1,$2,'invoice','draft','Altkunde','2026-01-10',1900,29997,5699,35696)`,
		`INSERT INTO invoice_items (tenant_id, invoice_id, description, quantity, unit_price, vat_rate) VALUES ($2,$1,'Altposition',3,9999,1900)`,
		`UPDATE invoices SET status='finalized', invoice_number='RE-2026-00001', hash='alt', e_invoice_xml='<alt/>', finalized_at=NOW() WHERE id=$1 AND tenant_id=$2`,
	} {
		_, err := pool.Exec(ctx, statement, invoice, tenant)
		must(t, err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO quotes (id, tenant_id, quote_number, status, customer_name, quote_date, vat_rate) VALUES ($1,$2,'AN-2026-00001','draft','Altkunde','2026-01-01',1900)`, quote, tenant)
	must(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO quote_items (tenant_id, quote_id, description, quantity, unit_price, vat_rate) VALUES ($2,$1,'Altposition',100000,1,1900)`, quote, tenant)
	must(t, err)
	stored := func() (text string) {
		must(t, pool.QueryRow(ctx, `SELECT (to_jsonb(i) - 'deductions' - 'amount_credited' - 'language' - 'cash_discount_pct' - 'cash_discount_days' - 'amount_discounted')::text || (SELECT string_agg((to_jsonb(x) - 'quantity' - 'equipment_id' - 'section' - 'category' - 'contents' - 'duration' - 'duration_unit' - 'duration_rate')::text, '') FROM invoice_items x WHERE x.invoice_id=i.id) FROM invoices i WHERE id=$1`, invoice).Scan(&text))
		return
	}
	old := stored()

	must(t, database.RunMigrations(ctx, pool, source))
	must(t, database.RunMigrations(ctx, pool, source))
	if stored() != old {
		t.Fatal("die Umstellung hat eine abgeschlossene Rechnung verändert")
	}
	repos := NewStore(pool).Repos()
	items, err := repos.Items.ListByInvoice(ctx, invoice, tenant)
	must(t, err)
	quoteItems, err := repos.QuoteItems.ListByQuote(ctx, quote, tenant)
	must(t, err)
	if len(items) != 1 || items[0].Quantity != domain.Whole(3) || len(quoteItems) != 1 || quoteItems[0].Quantity != domain.Whole(100_000) {
		t.Fatalf("Mengen verändert: %+v %+v", items, quoteItems)
	}
	_, err = pool.Exec(ctx, `UPDATE invoice_items SET quantity=2.5 WHERE invoice_id=$1`, invoice)
	mustFail(t, "Menge einer abgeschlossenen Rechnung ändern", err)
}

func TestDecimalQuantityThroughAllDocuments(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	issuer := &company{"Testfirma"}
	hours, err := domain.ParseQuantity("2.5")
	must(t, err)
	device := uuid.New()
	request := application.ItemRequest{EquipmentID: &device, Description: "Tontechnik", Quantity: hours, Unit: "Stunden", UnitPrice: 6550, VatRate: rate(1900), DiscountPct: 1000}

	quotes := application.NewQuoteService(store, issuer, mailer{}, "", zerolog.Nop())
	quote, err := quotes.Create(ctx, tenant, application.CreateQuoteRequest{CustomerName: "Kundin", QuoteDate: date(0), ValidUntil: date(10), Items: []application.ItemRequest{request}})
	must(t, err)
	if quote.TotalNet != 14738 { // 163,75 - 10 % = 147,375
		t.Fatalf("Angebot %d", quote.TotalNet)
	}
	quoteItems, err := store.Repos().QuoteItems.ListByQuote(ctx, quote.ID, tenant)
	must(t, err)
	if quoteItems[0].Quantity != hours {
		t.Fatalf("Angebotsmenge %s", quoteItems[0].Quantity)
	}

	_, err = quotes.UpdateStatus(ctx, quote.ID, tenant, domain.QuoteStatusSent)
	must(t, err)
	_, err = quotes.UpdateStatus(ctx, quote.ID, tenant, domain.QuoteStatusAccepted)
	must(t, err)
	converted, err := quotes.ConvertToInvoice(ctx, quote.ID, tenant, "2026-05-03")
	must(t, err)

	invoices := application.NewInvoiceService(store, issuer, mailer{}, zerolog.Nop())
	draft, err := invoices.Create(ctx, tenant, draftRequest(request))
	must(t, err)
	partial, err := invoices.CreatePartialInvoice(ctx, draft.ID, tenant, 50)
	must(t, err)
	parts, err := store.Repos().Items.ListByInvoice(ctx, partial.ID, tenant)
	must(t, err)
	if parts[0].Description != "Tontechnik (2,5 Stunden, Anteil 50 %)" || partial.TotalNet != 7369 {
		t.Fatalf("Teilrechnung %+v %d", parts[0], partial.TotalNet)
	}
	whole, err := invoices.Create(ctx, tenant, draftRequest(request))
	must(t, err)
	_, err = invoices.Finalize(ctx, whole.ID, tenant, "")
	must(t, err)
	reversal, err := invoices.CreateReversal(ctx, whole.ID, tenant, "Test", "")
	must(t, err)
	negative, err := store.Repos().Items.ListByInvoice(ctx, reversal.ID, tenant)
	must(t, err)
	if negative[0].Quantity != hours.Negated() || reversal.TotalNet != -14738 {
		t.Fatalf("Storno %+v %d", negative[0], reversal.TotalNet)
	}
	// Das Gerät bleibt über Angebot, Rechnung, Teilrechnung und Storno zugeordnet.
	for _, id := range []uuid.UUID{converted.ID, partial.ID, whole.ID, reversal.ID} {
		lines, err := store.Repos().Items.ListByInvoice(ctx, id, tenant)
		must(t, err)
		if lines[0].EquipmentID == nil || *lines[0].EquipmentID != device {
			t.Errorf("Gerät fehlt: %+v", lines[0])
		}
	}
}
