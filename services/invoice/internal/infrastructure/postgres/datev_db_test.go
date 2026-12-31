package postgres

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func datevSettings() application.UpdateDatevSettingsRequest {
	return application.UpdateDatevSettingsRequest{ConsultantNumber: 29098, ClientNumber: 55003, FiscalYearStartMonth: 1, AccountLength: 4,
		ChartOfAccounts: domain.ChartSKR03, CollectiveAccount: 10000}
}

// today exportiert nur den heutigen Tag, damit der Test nie zwei Wirtschaftsjahre trifft.
func today() application.DatevExportRequest {
	return application.DatevExportRequest{FromDate: application.Today(), ToDate: application.Today()}
}

func finalized(t *testing.T, service *application.InvoiceService, tenant uuid.UUID, name string, customer *uuid.UUID, kind string, items ...application.ItemRequest) *domain.Invoice {
	t.Helper()
	req := draftRequest(items...)
	req.CustomerName, req.CustomerID, req.InvoiceType, req.InvoiceDate, req.DueDate = name, customer, kind, application.Today(), application.Today()
	draft, err := service.Create(context.Background(), tenant, req)
	must(t, err)
	inv, err := service.Finalize(context.Background(), draft.ID, tenant, "")
	must(t, err)
	return inv
}

// credited schreibt zu einer Rechnung die genannten Positionen gut.
func credited(t *testing.T, service *application.InvoiceService, tenant, original uuid.UUID, items ...application.ItemRequest) *domain.Invoice {
	t.Helper()
	draft, err := service.CreateCreditNote(context.Background(), original, tenant)
	must(t, err)
	if len(items) > 0 {
		_, err = service.Update(context.Background(), draft.ID, tenant, application.UpdateInvoiceRequest{Items: &items})
		must(t, err)
	}
	credit, err := service.Finalize(context.Background(), draft.ID, tenant, "")
	must(t, err)
	return credit
}

func TestDebtorAccountsUnderConcurrency(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	invoices := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	datev := application.NewDatevService(store, zerolog.Nop())
	const customers = 15
	ids := map[uuid.UUID]bool{}
	for range customers { // alle heißen gleich
		id := uuid.New()
		ids[id] = true
		finalized(t, invoices, tenant, "Schmidt", &id, "", line(1000, 1900), line(1000, 700))
	}
	finalized(t, invoices, tenant, "Laufkundschaft", nil, "", line(1000, 1900))
	_, err := datev.UpdateSettings(ctx, tenant, datevSettings())
	must(t, err)

	var group sync.WaitGroup
	files, errs := make([]*application.DatevFile, 8), make([]error, 8)
	for i := range files {
		group.Add(1)
		go func() { defer group.Done(); files[i], errs[i] = datev.Export(ctx, tenant, today()) }()
	}
	group.Wait()
	for i, err := range errs {
		must(t, err)
		if files[i].Bookings != 2*customers+1 || bookings(files[i]) != bookings(files[0]) {
			t.Fatalf("Export %d weicht ab", i)
		}
	}
	accounts, err := store.Repos().Datev.ListAccounts(ctx, tenant)
	must(t, err)
	used := map[int64]bool{}
	for _, account := range accounts {
		if account.CustomerID != domain.CollectiveCustomer && (!ids[account.CustomerID] || account.AccountNumber < 10001 || account.AccountNumber > 10000+customers) {
			t.Fatalf("unerwartetes Konto: %+v", account)
		}
		used[account.AccountNumber] = true
	}
	if len(accounts) != customers+1 || len(used) != customers+1 {
		t.Fatalf("%d Konten, %d verschiedene Nummern", len(accounts), len(used))
	}

	// Gleiche Nummer gleichzeitig von Hand für zwei Kunden: genau einer gewinnt.
	var pair []uuid.UUID
	for id := range ids {
		pair = append(pair, id)
	}
	results := make([]error, 2)
	for i := range results {
		group.Add(1)
		go func() { defer group.Done(); _, results[i] = datev.UpdateDebtor(ctx, tenant, pair[i], 20000) }()
	}
	group.Wait()
	if (results[0] == nil) == (results[1] == nil) {
		t.Fatalf("genau eine Übernahme erwartet: %v", results)
	}
	// Die Regel gilt auch ohne den Dienst.
	_, err = store.pool.Exec(ctx, `INSERT INTO datev_accounts (tenant_id, customer_id, account_number) VALUES ($1,$2,20000)`, tenant, uuid.New())
	mustFail(t, "doppelte Nummer", err)
}

func bookings(file *application.DatevFile) string {
	return strings.SplitN(string(file.Data), "\r\n", 3)[2]
}

func TestDatevRenamingTenantsAndLength(t *testing.T) {
	ctx, store, tenant, other := context.Background(), NewStore(migrated(t)), uuid.New(), uuid.New()
	invoices := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	datev := application.NewDatevService(store, zerolog.Nop())
	id := uuid.New()
	finalized(t, invoices, tenant, "Alt GmbH", &id, "", line(1000, 1900))
	finalized(t, invoices, other, "Fremd GmbH", &id, "", line(1000, 1900))
	for _, firm := range []uuid.UUID{tenant, other} {
		_, err := datev.UpdateSettings(ctx, firm, datevSettings())
		must(t, err)
	}
	_, err := datev.Export(ctx, tenant, today())
	must(t, err)
	finalized(t, invoices, tenant, "Neu GmbH", &id, "", line(1000, 1900))
	file, err := datev.Export(ctx, tenant, today())
	must(t, err)
	if strings.Count(string(file.Data), ";10001;8400;") != 2 || strings.Contains(string(file.Data), "Fremd") {
		t.Fatalf("Umbenennung oder Mandantentrennung verletzt:\n%s", bookings(file))
	}
	debtors, err := datev.ListDebtors(ctx, tenant)
	must(t, err)
	if len(debtors) != 1 || debtors[0].CustomerName != "Neu GmbH" || *debtors[0].AccountNumber != 10001 {
		t.Fatalf("Kundenliste falsch: %+v", debtors)
	}
	foreign, err := datev.ListDebtors(ctx, other)
	must(t, err)
	if len(foreign) != 1 || foreign[0].AccountNumber != nil {
		t.Fatalf("andere Firma hat fremde Nummer: %+v", foreign)
	}
	// Dieselbe Nummer ist bei einer anderen Firma erlaubt.
	_, err = datev.UpdateDebtor(ctx, other, id, 10001)
	must(t, err)

	longer := datevSettings()
	longer.AccountLength, longer.CollectiveAccount = 6, 1000000
	saved, err := datev.UpdateSettings(ctx, tenant, longer)
	must(t, err)
	debtors, err = datev.ListDebtors(ctx, tenant)
	must(t, err)
	if *debtors[0].AccountNumber != 1000100 || saved.NextAccount != 1000200 {
		t.Fatalf("Kontenlänge nicht übernommen: %d %+v", *debtors[0].AccountNumber, saved)
	}
	_, err = datev.UpdateSettings(ctx, tenant, datevSettings())
	must(t, err)
	reloaded, err := datev.GetSettings(ctx, tenant)
	must(t, err)
	debtors, err = datev.ListDebtors(ctx, tenant)
	must(t, err)
	if *debtors[0].AccountNumber != 10001 || reloaded.CollectiveAccount != 10000 || reloaded.NextAccount != 10002 || !reloaded.Configured {
		t.Fatalf("Verkürzen falsch: %d %+v", *debtors[0].AccountNumber, reloaded)
	}
}

// Stornos heben ihren Beleg in Buchungsstapel und Auswertung genau auf, auch bei Gutschriften.
func TestReversalsCancelOut(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	invoices := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	datev := application.NewDatevService(store, zerolog.Nop())
	_, err := datev.UpdateSettings(ctx, tenant, datevSettings())
	must(t, err)
	id := uuid.New()
	proforma := finalized(t, invoices, tenant, "Kunde", &id, domain.InvoiceTypeProforma, line(1000, 1900))
	invoice := finalized(t, invoices, tenant, "Kunde", &id, "", line(1000, 1900))
	credit := credited(t, invoices, tenant, invoice.ID)
	for _, inv := range []*domain.Invoice{proforma, credit, invoice} {
		_, err := invoices.CreateReversal(ctx, inv.ID, tenant, "Fehler", "")
		must(t, err)
	}
	file, err := datev.Export(ctx, tenant, today())
	must(t, err)
	if file.Bookings != 4 || strings.Count(string(file.Data), `11,90;"S"`) != 2 || strings.Count(string(file.Data), `11,90;"H"`) != 2 {
		t.Fatalf("Stornos gleichen sich nicht aus:\n%s", bookings(file))
	}
	stats, err := invoices.Stats(ctx, tenant, domain.StatsFilter{From: application.Today(), To: application.Today()})
	must(t, err)
	if stats.InvoicedNet != 0 || stats.InvoicedVat != 0 || stats.InvoicedGross != 0 {
		t.Fatalf("Auswertung gleicht sich nicht aus: %+v", stats)
	}
}
