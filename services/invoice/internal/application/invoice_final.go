package application

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const advancesChanged = "Die Abschläge zu dieser Schlussrechnung haben sich geändert. Die Beträge wurden neu berechnet; bitte prüfen und erneut abschließen."

// CreateFinalInvoice legt aus dem Rechnungsentwurf eines Auftrags die Schlussrechnung als Entwurf
// an: alle Positionen, abzüglich der abgeschlossenen Teil- und Abschlagsrechnungen. Der
// Ausgangsentwurf bleibt erhalten; ein zweiter Aufruf liefert denselben Entwurf.
func (s *InvoiceService) CreateFinalInvoice(ctx context.Context, originalID, tenantID uuid.UUID) (*domain.Invoice, error) {
	var final *domain.Invoice
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		original, err := repos.Invoices.GetByIDForUpdate(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		if original.Status != domain.StatusDraft || original.InvoiceType != domain.InvoiceTypeInvoice {
			return conflict("Eine Schlussrechnung entsteht aus dem Rechnungsentwurf des Auftrags; diese Rechnung ist bereits voll berechnet.")
		}
		if final, err = activeFinal(ctx, repos, originalID, tenantID); err != nil {
			return err
		}
		if final != nil {
			if final.Status != domain.StatusDraft {
				return conflict("Zu diesem Auftrag gibt es bereits die Schlussrechnung %s.", final.InvoiceNumber)
			}
			return nil
		}
		partials, err := repos.Invoices.ListLinked(ctx, originalID, tenantID, domain.InvoiceTypePartial)
		if err != nil {
			return err
		}
		for _, partial := range partials {
			if partial.Status == domain.StatusDraft {
				return conflict("Zu diesem Auftrag gibt es noch eine Teilrechnung als Entwurf. Bitte zuerst abschließen oder löschen.")
			}
		}
		sources, err := repos.Items.ListByInvoice(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		if len(sources) == 0 {
			return badRequest("Der Entwurf hat keine Positionen.")
		}
		final = followUp(original, domain.InvoiceTypeFinal)
		final.DiscountPct, final.CashDiscount, final.Notes = original.DiscountPct, original.CashDiscount, original.Notes
		final.DueDate = addDays(final.InvoiceDate, max(daysBetween(original.InvoiceDate, original.DueDate), 0))
		if final.Deductions, err = collectDeductions(ctx, repos, final); err != nil {
			return err
		}
		if len(final.Deductions) == 0 {
			return conflict("Es gibt keine abgeschlossene Teil- oder Abschlagsrechnung, die abgezogen werden könnte. Der Entwurf kann direkt abgeschlossen werden.")
		}
		items := copyItems(sources, final.ID)
		if err := applyInvoiceTotals(final, items); err != nil {
			return err
		}
		return insertDraft(ctx, repos, final, items)
	})
	if err != nil {
		return nil, err
	}
	return final, nil
}

// followUp übernimmt Kunde, Projekt und Steuerangaben für einen Folgebeleg mit heutigem Datum.
func followUp(original *domain.Invoice, invoiceType string) *domain.Invoice {
	return &domain.Invoice{
		ID: uuid.New(), TenantID: original.TenantID, InvoiceType: invoiceType, Status: domain.StatusDraft,
		CustomerName: original.CustomerName, CustomerEmail: original.CustomerEmail, CustomerAddress: original.CustomerAddress,
		CustomerVatID: original.CustomerVatID, CustomerID: original.CustomerID, ProjectID: original.ProjectID,
		InvoiceDate: Today(), DueDate: Today(), PerformanceDate: original.PerformanceDate, VatRate: original.VatRate,
		Kleinunternehmer: original.Kleinunternehmer, IsReverseCharge: original.IsReverseCharge,
		OriginalInvoiceID: &original.ID, EInvoiceData: original.EInvoiceData,
	}
}

func copyItems(sources []*domain.InvoiceItem, invoiceID uuid.UUID) []*domain.InvoiceItem {
	items := make([]*domain.InvoiceItem, len(sources))
	for i, source := range sources {
		item := *source
		item.ID, item.InvoiceID = uuid.New(), invoiceID
		items[i] = &item
	}
	return items
}

func activeFinal(ctx context.Context, repos domain.Repositories, originalID, tenantID uuid.UUID) (*domain.Invoice, error) {
	finals, err := repos.Invoices.ListLinked(ctx, originalID, tenantID, domain.InvoiceTypeFinal)
	if err != nil || len(finals) == 0 {
		return nil, err
	}
	return finals[0], nil
}

// ownAdvance unterscheidet die Abschläge des Auftrags von Teilrechnungen anderer Aufträge.
func ownAdvance(inv, advance *domain.Invoice) bool {
	base := inv.ID
	if inv.OriginalInvoiceID != nil {
		base = *inv.OriginalInvoiceID
	}
	return advance.InvoiceType == domain.InvoiceTypeAdvance || advance.OriginalInvoiceID != nil && *advance.OriginalInvoiceID == base
}

// collectDeductions stellt alle abzuziehenden Belege zusammen. Stornierte Abschläge fehlen in der
// Liste; Gutschriften zu einem Abschlag mindern den Abzug.
func collectDeductions(ctx context.Context, repos domain.Repositories, final *domain.Invoice) ([]domain.Deduction, error) {
	advances, err := repos.Invoices.ListOpenAdvances(ctx, final)
	if err != nil {
		return nil, err
	}
	var deductions []domain.Deduction
	for _, advance := range advances {
		if !ownAdvance(final, advance) {
			continue
		}
		items, err := repos.Items.ListByInvoice(ctx, advance.ID, advance.TenantID)
		if err != nil {
			return nil, err
		}
		deductions = append(deductions, domain.DeductionOf(advance, items))
		credits, err := repos.Invoices.ListLinked(ctx, advance.ID, advance.TenantID, domain.InvoiceTypeCreditNote)
		if err != nil {
			return nil, err
		}
		for _, credit := range credits {
			if credit.Status == domain.StatusDraft {
				continue
			}
			if items, err = repos.Items.ListByInvoice(ctx, credit.ID, credit.TenantID); err != nil {
				return nil, err
			}
			deductions = append(deductions, domain.DeductionOf(credit, items).Negated())
		}
	}
	return deductions, nil
}

// checkDeductions verlangt dieselbe Besteuerung, sonst passten die Steuerbeträge nicht zusammen.
func checkDeductions(inv *domain.Invoice) error {
	for _, deduction := range inv.Listed() {
		if deduction.TaxRule != inv.TaxRule() {
			return badRequest("%s %s wurde mit einer anderen Steuerregel berechnet (Umsatzsteuer, Kleinunternehmer oder Reverse Charge) und kann so nicht abgezogen werden. Bitte die Regel angleichen oder den Abschlag stornieren und neu stellen.",
				invoiceTitle(deduction.InvoiceType), deduction.Number)
		}
	}
	return nil
}

// refuseDeducted schützt Belege, die eine gültige Schlussrechnung schon abgezogen hat.
func refuseDeducted(ctx context.Context, repos domain.Repositories, inv *domain.Invoice) error {
	final, err := repos.Invoices.DeductedIn(ctx, inv.ID, inv.TenantID)
	if err != nil || final == nil {
		return err
	}
	return conflict("%s ist in der Schlussrechnung %s abgezogen. Bitte zuerst die Schlussrechnung stornieren oder dazu eine Gutschrift erstellen.", inv.InvoiceNumber, final.InvoiceNumber)
}

// Advances nennt die Abschläge, die bei einem Entwurf noch abzuziehen wären.
func (s *InvoiceService) Advances(ctx context.Context, id, tenantID uuid.UUID) ([]domain.Advance, error) {
	inv, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	repos, result := s.store.Repos(), []domain.Advance{}
	if inv.Status != domain.StatusDraft || inv.InvoiceType != domain.InvoiceTypeInvoice && inv.InvoiceType != domain.InvoiceTypeFinal {
		return result, nil
	}
	advances, err := repos.Invoices.ListOpenAdvances(ctx, inv)
	if err != nil {
		return nil, err
	}
	for _, advance := range advances {
		items, err := repos.Items.ListByInvoice(ctx, advance.ID, tenantID)
		if err != nil {
			return nil, err
		}
		result = append(result, domain.Advance{Deduction: domain.DeductionOf(advance, items), Open: max(advance.Remaining(), 0), Credited: advance.AmountCredited, Own: ownAdvance(inv, advance)})
	}
	return result, nil
}

// refuseDoubleBilling verhindert, dass neben Abschlägen dieselbe Leistung noch einmal voll
// berechnet wird. separate bestätigt, dass die Rechnung eine andere Leistung betrifft.
func refuseDoubleBilling(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, separate bool) error {
	final, err := activeFinal(ctx, repos, inv.ID, inv.TenantID)
	if err != nil {
		return err
	}
	if final != nil {
		return conflict("Zu diesem Entwurf gibt es bereits eine Schlussrechnung. Ein Abschluss würde die Leistung doppelt berechnen.")
	}
	partials, err := repos.Invoices.SumPartialPercentage(ctx, inv.ID, inv.TenantID)
	if err != nil {
		return err
	}
	if partials > 0 {
		return conflict("Zu diesem Entwurf gibt es Teilrechnungen über %d %%. Ein Abschluss würde die Leistung doppelt berechnen. Bitte stattdessen eine Schlussrechnung erstellen.", partials)
	}
	if separate || inv.InvoiceType != domain.InvoiceTypeInvoice {
		return nil
	}
	advances, err := repos.Invoices.ListOpenAdvances(ctx, inv)
	if err != nil || len(advances) == 0 {
		return err
	}
	numbers := make([]string, len(advances))
	for i, advance := range advances {
		numbers[i] = advance.InvoiceNumber
	}
	return conflict("Zu diesem Projekt sind bereits Abschläge berechnet (%s). Bitte eine Schlussrechnung erstellen, damit sie abgezogen werden, oder bestätigen, dass diese Rechnung eine andere Leistung betrifft.", strings.Join(numbers, ", "))
}

// Related liefert alle verknüpften Belege in beide Richtungen.
func (s *InvoiceService) Related(ctx context.Context, id, tenantID uuid.UUID) ([]*domain.Invoice, error) {
	if _, err := s.GetByID(ctx, id, tenantID); err != nil {
		return nil, err
	}
	return s.store.Repos().Invoices.ListRelated(ctx, id, tenantID)
}
