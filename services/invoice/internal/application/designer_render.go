package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Arten festgeschriebener Gestaltungen.
const (
	freezeInvoice = "invoice"
	freezeQuote   = "quote"
)

// WithDesign schaltet die eigene Gestaltung der Belege ein.
func (s *InvoiceService) WithDesign(design *Designer) *InvoiceService { s.design = design; return s }

// WithDesign schaltet die eigene Gestaltung der Belege ein.
func (s *QuoteService) WithDesign(design *Designer) *QuoteService { s.design = design; return s }

// WithDesign schaltet die eigene Gestaltung der Belege ein.
func (s *DunningService) WithDesign(design *Designer) *DunningService { s.design = design; return s }

func sameID(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// forInvoice stellt die Gestaltung für den Abschluss zusammen; ohne Designer bleibt es
// bei der bisherigen Darstellung.
func (d *Designer) forInvoice(ctx context.Context, inv *domain.Invoice, issuer *domain.Issuer, authorization string) (*domain.LayoutSnapshot, error) {
	if d == nil {
		return nil, nil
	}
	request := invoiceDesign(inv, issuer, authorization, true)
	request.current = inv.InvoiceType == domain.InvoiceTypeReversal
	return d.resolve(ctx, request)
}

// designedInvoice erzeugt das PDF; mit XML entsteht eine ZUGFeRD-Rechnung (PDF/A-3).
func designedInvoice(data InvoicePDFData, snapshot *domain.LayoutSnapshot, xml []byte) ([]byte, error) {
	raw, err := renderSheet(invoiceSheet(data), data.Company, snapshot)
	if err != nil || xml == nil {
		return raw, err
	}
	return embedInvoice(data, raw, xml)
}

func (d *Designer) dunningLetter(ctx context.Context, data DunningPDFData, authorization string, final bool) ([]byte, error) {
	inv := data.Invoice
	request := designRequest{kind: domain.LayoutDunning, tenantID: inv.TenantID, documentID: data.Entry.ID, customerID: inv.CustomerID, projectID: inv.ProjectID,
		language: inv.Language, authorization: authorization, fallback: issuerContact(&data.Company), current: true, final: final}
	snapshot, err := d.resolve(ctx, request)
	if err != nil {
		return nil, err
	}
	return renderSheet(dunningSheet(data), data.Company, snapshot)
}

// RecordAuthor merkt sich den Ersteller einer Rechnung als Ansprechpartner.
func (s *InvoiceService) RecordAuthor(ctx context.Context, tenantID, id uuid.UUID, authorization string) {
	if s.design != nil {
		s.design.RememberAuthor(ctx, tenantID, id, authorization)
	}
}

// RecordAuthor merkt sich den Ersteller eines Angebots oder der daraus erzeugten Rechnung.
func (s *QuoteService) RecordAuthor(ctx context.Context, tenantID, id uuid.UUID, authorization string) {
	if s.design != nil {
		s.design.RememberAuthor(ctx, tenantID, id, authorization)
	}
}
