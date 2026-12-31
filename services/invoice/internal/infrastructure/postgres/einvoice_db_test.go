package postgres

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type fullCompany struct{ issuer domain.Issuer }

func (c *fullCompany) Current(context.Context, string) (*domain.Issuer, error) {
	issuer := c.issuer
	return &issuer, nil
}

func eInvoiceCompany() *fullCompany {
	return &fullCompany{domain.Issuer{Name: "Testfirma", Street: "Musterweg 1", Zip: "12345", City: "Musterstadt", Country: "DE", Phone: "030 123456",
		Email: "firma@example.com", TaxNumber: "12/345/67890", VatID: "DE123456789", IBAN: "DE02120300000000202051", ContactName: "Erika Muster"}}
}

func eInvoiceRequest(format string) application.CreateInvoiceRequest {
	request := draftRequest(line(10000, 1900), line(500, 700))
	request.CustomerVatID = "ATU12345678"
	request.EInvoiceData = domain.EInvoiceData{EInvoiceFormat: format, CustomerStreet: "Ring 2", CustomerZip: "1010", CustomerCity: "Wien", CustomerCountry: "AT",
		CustomerReference: "K-1", CustomerElectronicAddress: "kunde@example.org", PurchaseOrderNumber: "PO-1", PaymentMeansCode: "58"}
	return request
}

// Das XML entsteht beim Abschluss und ist danach auch für die Datenbank unveränderlich.
func TestEInvoiceIsSealed(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	issuer := eInvoiceCompany()
	service := application.NewInvoiceService(store, issuer, mailer{}, zerolog.Nop())
	draft, err := service.Create(ctx, tenant, eInvoiceRequest(einvoice.FormatXRechnung))
	must(t, err)
	read, err := service.GetByID(ctx, draft.ID, tenant)
	must(t, err)
	if read.EInvoiceData != draft.EInvoiceData || read.CustomerElectronicAddressScheme != "EM" || read.CustomerAddress != "Ring 2\n1010 Wien\nÖsterreich" {
		t.Fatalf("Angaben nicht gespeichert: %+v", read)
	}
	_, _, err = service.EInvoiceXML(ctx, draft.ID, tenant)
	mustFail(t, "XML vor dem Abschluss", err)

	// Fehlt eine Angabe, wird keine Nummer verbraucht und nichts abgeschlossen.
	issuer.issuer.ContactName = ""
	check, err := service.CheckEInvoice(ctx, draft.ID, tenant, "")
	must(t, err)
	if len(check.Missing) != 1 {
		t.Fatalf("Prüfung: %+v", check)
	}
	_, err = service.Finalize(ctx, draft.ID, tenant, "")
	mustFail(t, "Abschluss ohne Ansprechpartner", err)
	issuer.issuer.ContactName = "Erika Muster"
	_, err = store.pool.Exec(ctx, `UPDATE invoices SET status='finalized' WHERE id=$1`, draft.ID)
	mustFail(t, "Abschluss ohne XML", err)

	final, err := service.Finalize(ctx, draft.ID, tenant, "")
	must(t, err)
	if final.InvoiceNumber[len(final.InvoiceNumber)-5:] != "00001" {
		t.Fatalf("Nummer verbraucht: %s", final.InvoiceNumber)
	}
	number, xml, err := service.EInvoiceXML(ctx, draft.ID, tenant)
	must(t, err)
	received, err := einvoice.Read(xml)
	must(t, err)
	if number != final.InvoiceNumber || received.Document.Number != number || received.Document.Totals.Gross != final.TotalGross || received.Document.Buyer.VatID != "ATU12345678" {
		t.Fatalf("XML passt nicht zur Rechnung: %+v", received.Document)
	}
	_, _, err = service.EInvoiceXML(ctx, draft.ID, uuid.New())
	mustFail(t, "XML einer fremden Firma", err)
	for _, sql := range []string{
		`UPDATE invoices SET e_invoice_xml='<x/>' WHERE id=$1`, `UPDATE invoices SET e_invoice_xml=NULL WHERE id=$1`,
		`UPDATE invoices SET e_invoice_format='zugferd' WHERE id=$1`, `UPDATE invoices SET leitweg_id='1' WHERE id=$1`,
		`UPDATE invoices SET customer_city='x' WHERE id=$1`, `UPDATE invoices SET tax_note='x' WHERE id=$1`,
	} {
		_, err := store.pool.Exec(ctx, sql, draft.ID)
		mustFail(t, sql, err)
	}
	// Spätere Änderungen an den Firmendaten berühren die Datei nicht; Status und Zahlung bleiben möglich.
	issuer.issuer.Name = "Neue Firma"
	_, err = service.MarkSent(ctx, draft.ID, tenant)
	must(t, err)
	_, err = service.AddPayment(ctx, draft.ID, tenant, application.AddPaymentRequest{Amount: 1})
	must(t, err)
	_, again, err := service.EInvoiceXML(ctx, draft.ID, tenant)
	must(t, err)
	if !bytes.Equal(xml, again) {
		t.Fatal("XML hat sich geändert")
	}

	reversal, err := service.CreateReversal(ctx, draft.ID, tenant, "Fehler", "")
	must(t, err)
	_, xml, err = service.EInvoiceXML(ctx, reversal.ID, tenant)
	must(t, err)
	received, err = einvoice.Read(xml)
	must(t, err)
	if d := received.Document; d.TypeCode != "384" || d.Totals.Gross != -final.TotalGross || len(d.Preceding) != 1 || d.Preceding[0].Number != final.InvoiceNumber {
		t.Fatalf("Storno: %+v", d)
	}
}

func TestZugferdPDFContainsSealedXML(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	service := application.NewInvoiceService(store, eInvoiceCompany(), mailer{}, zerolog.Nop())
	source, err := service.Create(ctx, tenant, eInvoiceRequest(einvoice.FormatZUGFeRD))
	must(t, err)
	partial, err := service.CreatePartialInvoice(ctx, source.ID, tenant, 30)
	must(t, err)
	_, err = service.Finalize(ctx, partial.ID, tenant, "")
	must(t, err)
	_, raw, err := service.RenderPDF(ctx, partial.ID, tenant, "")
	must(t, err)
	_, xml, err := service.EInvoiceXML(ctx, partial.ID, tenant)
	must(t, err)
	received, err := einvoice.Read(raw)
	must(t, err)
	if !bytes.Contains(raw, xml) || received.Document.TypeCode != "326" {
		t.Fatalf("PDF enthält das gespeicherte XML nicht (%+v)", received.Document)
	}

	// Nur PDF: kein XML, Abschluss wie bisher.
	plain, err := service.Create(ctx, tenant, draftRequest(line(100, 1900)))
	must(t, err)
	_, err = service.Finalize(ctx, plain.ID, tenant, "")
	must(t, err)
	_, _, err = service.EInvoiceXML(ctx, plain.ID, tenant)
	mustFail(t, "XML ohne Format", err)
}
