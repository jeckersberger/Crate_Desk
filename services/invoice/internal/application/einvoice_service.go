package application

import (
	"context"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// EInvoiceCheck nennt vor dem Abschluss, was der E-Rechnung noch fehlt.
type EInvoiceCheck struct {
	Format  string   `json:"format"`
	Missing []string `json:"missing" translate:"true"`
}

// CheckEInvoice prüft einen Entwurf mit den aktuellen Firmendaten.
func (s *InvoiceService) CheckEInvoice(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*EInvoiceCheck, error) {
	inv, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	check := &EInvoiceCheck{Format: inv.EInvoiceFormat, Missing: []string{}}
	if inv.EInvoiceFormat == "" || inv.Status != domain.StatusDraft {
		return check, nil
	}
	items, err := s.store.Repos().Items.ListByInvoice(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, err
	}
	for _, gap := range issuerGaps(issuer) {
		check.Missing = append(check.Missing, gap+" der eigenen Firma (Einstellungen, Firma)")
	}
	original, err := corrected(ctx, s.store.Repos(), inv)
	if err != nil {
		return nil, err
	}
	if err := applyInvoiceTotals(inv, items); err != nil {
		return nil, err
	}
	if chargesVatAsSmallBusiness(inv, issuer) {
		check.Missing = append(check.Missing, smallBusinessHint)
	}
	_, missing := buildEInvoice(inv, items, issuer, original)
	check.Missing = append(check.Missing, missing...)
	return check, nil
}

// EInvoiceXML liefert das beim Abschluss gespeicherte XML unverändert.
func (s *InvoiceService) EInvoiceXML(ctx context.Context, id, tenantID uuid.UUID) (string, []byte, error) {
	inv, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return "", nil, err
	}
	xml, err := s.store.Repos().Invoices.EInvoiceXML(ctx, id, tenantID)
	if err != nil {
		return "", nil, err
	}
	if len(xml) == 0 {
		return "", nil, apperrors.Wrap(apperrors.ErrNotFound, "Zu dieser Rechnung gibt es keine E-Rechnung. Sie entsteht beim Abschluss, wenn ein Format gewählt ist.")
	}
	return inv.InvoiceNumber, xml, nil
}
