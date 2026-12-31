package postgres

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Die Sprache gilt für den Beleg, geht auf Folgebelege über und steht nach dem Abschluss fest.
func TestDocumentLanguageIsSealedAndInherited(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	invoices := application.NewInvoiceService(store, eInvoiceCompany(), mailer{}, zerolog.Nop())
	language := func(inv *domain.Invoice, err error) string {
		t.Helper()
		must(t, err)
		read, err := invoices.GetByID(ctx, inv.ID, tenant)
		must(t, err)
		return read.Language
	}

	german := draftRequest(line(10000, 1900))
	if got := language(invoices.Create(ctx, tenant, german)); got != "de" {
		t.Errorf("Vorgabe %q", got)
	}
	unknown := draftRequest(line(10000, 1900))
	unknown.Language = "xx"
	_, err := invoices.Create(ctx, tenant, unknown)
	mustFail(t, "unbekannte Sprache", err)

	request := draftRequest(line(10000, 1900))
	request.Language = "en"
	draft, err := invoices.Create(ctx, tenant, request)
	must(t, err)
	partial, err := invoices.CreatePartialInvoice(ctx, draft.ID, tenant, 50)
	if got := language(partial, err); got != "en" {
		t.Errorf("Teilrechnung %q", got)
	}
	_, err = store.pool.Exec(ctx, `DELETE FROM invoices WHERE id=$1`, partial.ID)
	must(t, err)
	final, err := invoices.Finalize(ctx, draft.ID, tenant, "")
	if got := language(final, err); got != "en" {
		t.Errorf("Abschluss %q", got)
	}
	_, err = store.pool.Exec(ctx, `UPDATE invoices SET language='de' WHERE id=$1`, draft.ID)
	mustFail(t, "Sprache nach dem Abschluss ändern", err)
	reversal, err := invoices.CreateReversal(ctx, draft.ID, tenant, "Fehler", "")
	if got := language(reversal, err); got != "en" || reversal.Notes != "Cancellation of invoice "+final.InvoiceNumber {
		t.Errorf("Storno %q %q", got, reversal.Notes)
	}
}

func TestQuoteLanguageReachesTheInvoice(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	quotes := application.NewQuoteService(store, eInvoiceCompany(), mailer{}, "https://rental.example", zerolog.Nop())
	var request application.CreateQuoteRequest
	must(t, json.Unmarshal([]byte(`{"language":"en","customer_name":"Customer Ltd","customer_email":"c@example.com","items":[{"description":"Truss","quantity":2,"unit":"Stück","unit_price":5000}]}`), &request))
	quote, err := quotes.Create(ctx, tenant, request)
	must(t, err)
	if quote.Language != "en" {
		t.Fatalf("Angebot %q", quote.Language)
	}
	for _, status := range []string{domain.QuoteStatusSent, domain.QuoteStatusAccepted} {
		_, err = store.pool.Exec(ctx, `UPDATE quotes SET status=$2 WHERE id=$1`, quote.ID, status)
		must(t, err)
	}
	var language, notes string
	_, err = quotes.ConvertToInvoice(ctx, quote.ID, tenant, "")
	must(t, err)
	must(t, store.pool.QueryRow(ctx, `SELECT language, notes FROM invoices WHERE quote_id=$1`, quote.ID).Scan(&language, &notes))
	if language != "en" || notes[:12] != "As per quote" {
		t.Errorf("Rechnung %q %q", language, notes)
	}
}
