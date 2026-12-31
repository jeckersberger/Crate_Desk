package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// CreateReversal storniert eine abgeschlossene Rechnung: Die Stornorechnung wird
// sofort abgeschlossen, das Original im selben Schritt auf "cancelled" gesetzt.
func (s *InvoiceService) CreateReversal(ctx context.Context, originalID, tenantID uuid.UUID, reason, authorization string) (*domain.Invoice, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, badRequest("Bitte einen Stornogrund angeben.")
	}
	if err := validateLength("Der Stornogrund", reason, maxShortLength); err != nil {
		return nil, err
	}
	original, err := s.GetByID(ctx, originalID, tenantID)
	if err != nil {
		return nil, err
	}
	if !original.CanReverse() {
		return nil, conflict("Diese Rechnung kann nicht storniert werden (nur abgeschlossene, noch nicht stornierte Rechnungen).")
	}
	issuer, err := s.requireIssuer(ctx, authorization)
	if err != nil {
		return nil, err
	}
	// Die Stornorechnung ist ein neuer Beleg und folgt der heutigen Gestaltung.
	planned := *original
	planned.ID, planned.InvoiceType = uuid.New(), domain.InvoiceTypeReversal
	snapshot, err := s.design.forInvoice(ctx, &planned, issuer, authorization)
	if err != nil {
		return nil, err
	}
	var reversal *domain.Invoice
	err = s.store.InTx(ctx, func(repos domain.Repositories) error {
		if err := repos.Invoices.LockChain(ctx, tenantID); err != nil {
			return err
		}
		original, err := repos.Invoices.GetByIDForUpdate(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		if !original.CanReverse() {
			return conflict("Diese Rechnung wurde bereits storniert.")
		}
		if err := errors.Join(refuseDeducted(ctx, repos, original), refuseCredited(ctx, repos, original)); err != nil {
			return err
		}
		sources, err := repos.Items.ListByInvoice(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		reversal = &domain.Invoice{
			ID: planned.ID, TenantID: tenantID, InvoiceType: domain.InvoiceTypeReversal, Status: domain.StatusDraft,
			CustomerName: original.CustomerName, CustomerEmail: original.CustomerEmail, CustomerAddress: original.CustomerAddress,
			CustomerVatID: original.CustomerVatID, CustomerID: original.CustomerID, ProjectID: original.ProjectID,
			InvoiceDate: Today(), PerformanceDate: original.PerformanceDate, VatRate: original.VatRate,
			Kleinunternehmer: original.Kleinunternehmer, IsReverseCharge: original.IsReverseCharge, DiscountPct: original.DiscountPct,
			TotalNet: -original.TotalNet, TotalVat: -original.TotalVat, TotalGross: -original.TotalGross,
			Notes: inLanguage(original.Language).sayf("Stornierung zu Rechnung %s", original.InvoiceNumber), OriginalInvoiceID: &originalID, CancellationReason: reason,
			EInvoiceData: original.EInvoiceData,
		}
		items := make([]*domain.InvoiceItem, len(sources))
		for i, source := range sources {
			item := *source
			item.ID, item.InvoiceID, item.Quantity = uuid.New(), reversal.ID, source.Quantity.Negated()
			items[i] = &item
		}
		for _, deduction := range original.Deductions {
			reversal.Deductions = append(reversal.Deductions, deduction.Negated())
		}
		if err := insertDraft(ctx, repos, reversal, items); err != nil {
			return err
		}
		if err := seal(ctx, repos, reversal, items, issuer, original, snapshot); err != nil {
			return err
		}
		if original.InvoiceType == domain.InvoiceTypeCreditNote && original.OriginalInvoiceID != nil {
			corrected, err := repos.Invoices.GetByIDForUpdate(ctx, *original.OriginalInvoiceID, tenantID)
			if err != nil {
				return err
			}
			if err := credit(ctx, repos, corrected, -original.TotalGross); err != nil {
				return err
			}
		}
		return repos.Invoices.UpdateStatus(ctx, originalID, tenantID, domain.StatusCancelled)
	})
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("original_id", originalID.String()).Str("reversal", reversal.InvoiceNumber).Msg("invoice reversed")
	return reversal, nil
}
