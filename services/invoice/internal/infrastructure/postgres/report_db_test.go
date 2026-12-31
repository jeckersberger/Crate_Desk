package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func TestCustomerReportCountsEveryDocumentOnce(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	service := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	city, club := uuid.New(), uuid.New()

	paid := finalized(t, service, tenant, "Stadt Musterau", &city, "", line(10000, 1900))
	_, err := service.AddPayment(ctx, paid.ID, tenant, application.AddPaymentRequest{Amount: 1900})
	must(t, err)
	credited(t, service, tenant, paid.ID, line(2000, 1900))
	finalized(t, service, tenant, "Stadt Musterau", &city, domain.InvoiceTypeProforma, line(99900, 1900))
	reversed := finalized(t, service, tenant, "Stadt Musterau", &city, "", line(5000, 1900))
	_, err = service.CreateReversal(ctx, reversed.ID, tenant, "Fehler", "")
	must(t, err)

	// Teilrechnung: Nur die abgeschlossenen 40 % zählen, nicht der Ausgangsentwurf.
	request := draftRequest(line(100000, 1900))
	request.CustomerName, request.CustomerID, request.InvoiceDate, request.DueDate = "Verein alt", &club, application.Today(), application.Today()
	draft, err := service.Create(ctx, tenant, request)
	must(t, err)
	partial, err := service.CreatePartialInvoice(ctx, draft.ID, tenant, 40)
	must(t, err)
	_, err = service.Finalize(ctx, partial.ID, tenant, "")
	must(t, err)

	// Ohne Kundenverknüpfung entscheidet der Name, unabhängig von Schreibweise.
	finalized(t, service, tenant, "Laufkundschaft", nil, "", line(100, 1900))
	finalized(t, service, tenant, " laufkundschaft ", nil, "", line(200, 1900))
	finalized(t, service, uuid.New(), "Stadt Musterau", &city, "", line(77700, 1900))

	rows, err := service.CustomerReport(ctx, tenant, application.Today(), application.Today())
	must(t, err)
	if len(rows) != 3 {
		t.Fatalf("%d Zeilen: %+v", len(rows), rows)
	}
	if r := rows[0]; *r.CustomerID != club || r.InvoicedNet != 40000 || r.Received != 0 || r.Open != 47600 {
		t.Errorf("Teilrechnung: %+v", r)
	}
	if r := rows[1]; *r.CustomerID != city || r.InvoicedNet != 8000 || r.Received != 1900 || r.Open != 10000-2380 {
		t.Errorf("Gutschrift und Storno: %+v", r)
	}
	if r := rows[2]; r.CustomerID != nil || r.InvoicedNet != 300 || r.CustomerName != "laufkundschaft" {
		t.Errorf("ohne Verknüpfung: %+v", r)
	}
	// Außerhalb des Zeitraums bleibt nur der heutige offene Stand.
	rows, err = service.CustomerReport(ctx, tenant, "2020-01-01", "2020-12-31")
	must(t, err)
	for _, r := range rows {
		if r.InvoicedNet != 0 || r.Received != 0 || r.Open == 0 {
			t.Errorf("anderer Zeitraum: %+v", r)
		}
	}
}

func TestProjectReportKnowsWhatIsBilled(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	service := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	create := func(project uuid.UUID, kind string) *domain.Invoice {
		request := draftRequest(line(10000, 1900))
		request.ProjectID, request.InvoiceType = &project, kind
		draft, err := service.Create(ctx, tenant, request)
		must(t, err)
		return draft
	}
	finalize := func(id uuid.UUID) { _, err := service.Finalize(ctx, id, tenant, ""); must(t, err) }

	full, half, both, onlyDraft, cancelled := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	finalize(create(full, "").ID)
	base := create(half, "")
	partial, err := service.CreatePartialInvoice(ctx, base.ID, tenant, 50)
	must(t, err)
	finalize(partial.ID)
	base = create(both, "")
	for _, percentage := range []int{30, 70} {
		partial, err := service.CreatePartialInvoice(ctx, base.ID, tenant, percentage)
		must(t, err)
		finalize(partial.ID)
	}
	create(onlyDraft, "")
	reversed := create(cancelled, "")
	finalize(reversed.ID)
	_, err = service.CreateReversal(ctx, reversed.ID, tenant, "Fehler", "")
	must(t, err)

	rows, err := service.ProjectReport(ctx, tenant)
	must(t, err)
	got := map[uuid.UUID]domain.ProjectBilling{}
	for _, row := range rows {
		got[row.ProjectID] = *row
	}
	for name, want := range map[string]domain.ProjectBilling{
		"Rechnung": {ProjectID: full, Billed: true, InvoicedNet: 10000}, "halbe Teilrechnung": {ProjectID: half, InvoicedNet: 5000},
		"Teilrechnungen komplett": {ProjectID: both, Billed: true, InvoicedNet: 10000}, "nur Entwurf": {ProjectID: onlyDraft, OpenDocuments: 1},
		"storniert": {ProjectID: cancelled},
	} {
		if got[want.ProjectID] != want {
			t.Errorf("%s: %+v statt %+v", name, got[want.ProjectID], want)
		}
	}
	if rows, err := service.ProjectReport(ctx, uuid.New()); err != nil || len(rows) != 0 {
		t.Fatalf("fremde Firma: %v %v", rows, err)
	}
}

func TestEquipmentReportNeedsLinkedLines(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	service := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	device := uuid.New()
	finalized(t, service, tenant, "Kunde", nil, "", line(10000, 1900))
	report, err := service.EquipmentReport(ctx, tenant, application.Today(), application.Today())
	must(t, err)
	if report.Linked || len(report.Rows) != 0 {
		t.Fatalf("ohne Verknüpfung: %+v", report)
	}

	request := draftRequest(application.ItemRequest{Description: "Lautsprecher", Quantity: domain.Whole(3), UnitPrice: 1000, VatRate: rate(1900), DiscountPct: 1000, EquipmentID: &device}, line(5000, 1900))
	request.DiscountPct, request.InvoiceDate, request.DueDate = 1000, application.Today(), application.Today()
	draft, err := service.Create(ctx, tenant, request)
	must(t, err)
	_, err = service.Finalize(ctx, draft.ID, tenant, "")
	must(t, err)
	request.Items[0].Quantity = domain.Whole(1)
	credited(t, service, tenant, draft.ID, request.Items...)
	report, err = service.EquipmentReport(ctx, tenant, application.Today(), application.Today())
	must(t, err)
	// (3 - 1) x 10,00 abzüglich 10 % auf die Position und 10 % auf den Beleg.
	if !report.Linked || len(report.Rows) != 1 || report.Rows[0].EquipmentID != device || report.Rows[0].InvoicedNet != 1620 {
		t.Fatalf("mit Verknüpfung: %+v", report.Rows)
	}
}
