package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func TestInvoicesOfOneCustomer(t *testing.T) {
	ctx, store, tenant, customer := context.Background(), NewStore(migrated(t)), uuid.New(), uuid.New()
	service := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	other := uuid.New()
	for _, id := range []*uuid.UUID{&customer, &customer, &other, nil} {
		request := draftRequest(line(100, 1900))
		request.CustomerID = id
		_, err := service.Create(ctx, tenant, request)
		must(t, err)
	}
	count := func(tenant uuid.UUID, filter domain.InvoiceFilter) int64 {
		t.Helper()
		filter.Page, filter.PerPage = 1, 20
		_, total, err := service.List(ctx, tenant, filter)
		must(t, err)
		return total
	}
	if n := count(tenant, domain.InvoiceFilter{CustomerID: &customer, Status: "draft"}); n != 2 {
		t.Fatalf("Entwürfe des Kunden: %d", n)
	}
	if n := count(tenant, domain.InvoiceFilter{CustomerID: &customer, Status: "open"}); n != 0 {
		t.Fatalf("offene Rechnungen: %d", n)
	}
	if n := count(uuid.New(), domain.InvoiceFilter{CustomerID: &customer}); n != 0 {
		t.Fatalf("fremde Firma: %d", n)
	}

	quotes := application.NewQuoteService(store, &company{"Testfirma"}, mailer{}, "", zerolog.Nop())
	for _, id := range []*uuid.UUID{&customer, &other} {
		_, err := quotes.Create(ctx, tenant, application.CreateQuoteRequest{CustomerName: "Kundin", CustomerID: id, QuoteDate: date(0), ValidUntil: date(10), Items: []application.ItemRequest{line(100, 1900)}})
		must(t, err)
	}
	found, total, err := quotes.List(ctx, tenant, domain.QuoteFilter{Page: 1, PerPage: 20, CustomerID: &customer})
	must(t, err)
	if total != 1 || *found[0].CustomerID != customer {
		t.Fatalf("Angebote des Kunden: %d", total)
	}
}
