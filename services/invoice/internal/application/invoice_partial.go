package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// CreatePartialInvoiceRequest holds the data for creating a partial invoice.
type CreatePartialInvoiceRequest struct {
	Percentage int `json:"percentage"`
}

// CreatePartialInvoice legt aus einem Entwurf eine Teilrechnung als neuen Entwurf an.
// Der Ausgangsentwurf bleibt Grundlage; alle Teilrechnungen zusammen ergeben höchstens 100 %.
func (s *InvoiceService) CreatePartialInvoice(ctx context.Context, originalID, tenantID uuid.UUID, percentage int) (*domain.Invoice, error) {
	if percentage < 1 || percentage > 100 {
		return nil, badRequest("Der Prozentsatz muss zwischen 1 und 100 liegen.")
	}
	var partial *domain.Invoice
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		original, err := repos.Invoices.GetByIDForUpdate(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		if original.Status != domain.StatusDraft || original.InvoiceType != domain.InvoiceTypeInvoice {
			return conflict("Teilrechnungen sind nur aus einem Rechnungsentwurf möglich; eine abgeschlossene Rechnung ist bereits voll berechnet.")
		}
		final, err := activeFinal(ctx, repos, originalID, tenantID)
		if err != nil {
			return err
		}
		if final != nil {
			return conflict("Zu diesem Auftrag gibt es bereits eine Schlussrechnung. Weitere Teilrechnungen sind erst möglich, wenn sie gelöscht oder storniert ist.")
		}
		used, err := repos.Invoices.SumPartialPercentage(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		if used+percentage > 100 {
			return conflict("Es sind bereits %d %% in Teilrechnungen berechnet; möglich sind noch %d %%.", used, 100-used)
		}
		sources, err := repos.Items.ListByInvoice(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		if len(sources) == 0 {
			return badRequest("Der Entwurf hat keine Positionen.")
		}
		today := Today()
		partial = &domain.Invoice{
			ID: uuid.New(), TenantID: tenantID, InvoiceType: domain.InvoiceTypePartial, Status: domain.StatusDraft,
			CustomerName: original.CustomerName, CustomerEmail: original.CustomerEmail, CustomerAddress: original.CustomerAddress,
			CustomerVatID: original.CustomerVatID, CustomerID: original.CustomerID, ProjectID: original.ProjectID,
			InvoiceDate: today, DueDate: addDays(today, max(daysBetween(original.InvoiceDate, original.DueDate), 0)),
			PerformanceDate: original.PerformanceDate, VatRate: original.VatRate, Kleinunternehmer: original.Kleinunternehmer,
			IsReverseCharge: original.IsReverseCharge, DiscountPct: original.DiscountPct, CashDiscount: original.CashDiscount, Notes: original.Notes,
			OriginalInvoiceID: &originalID, PartialPercentage: &percentage,
			EInvoiceData: original.EInvoiceData,
		}
		items, w := make([]*domain.InvoiceItem, len(sources)), inLanguage(partial.Language)
		for i, source := range sources {
			line := domain.Line{Quantity: source.Quantity, UnitPrice: source.UnitPrice, DiscountPct: source.DiscountPct}
			share := domain.Line{Quantity: domain.Whole(1), UnitPrice: line.LineNet(), DiscountPct: domain.BasisPoints - int64(percentage)*100}
			items[i] = &domain.InvoiceItem{
				Usage: domain.Usage{Section: source.Section, Category: source.Category}, ID: uuid.New(), TenantID: tenantID, InvoiceID: partial.ID, Quantity: domain.Whole(1), Unit: "pauschal",
				Description: w.sayf("%s (%s %s, Anteil %d %%)", w.withDuration(source.Description, source.Usage), w.quantity(source.Quantity), w.known(source.Unit), percentage),
				UnitPrice:   share.LineNet(), VatRate: source.VatRate, Position: source.Position, EquipmentID: source.EquipmentID,
			}
		}
		if used > 0 && used+percentage == 100 {
			if err := settleRemainder(ctx, repos, original, sources, partial, items); err != nil {
				return err
			}
		}
		if err := applyInvoiceTotals(partial, items); err != nil {
			return err
		}
		return insertDraft(ctx, repos, partial, items)
	})
	if err != nil {
		return nil, err
	}
	return partial, nil
}

// settleRemainder gleicht Rundungscents in der letzten Teilrechnung aus, damit alle
// Teilrechnungen zusammen je Steuersatz genau das Netto des Auftrags ergeben. Größere
// Unterschiede stammen aus bearbeiteten Entwürfen und bleiben unverändert.
func settleRemainder(ctx context.Context, repos domain.Repositories, original *domain.Invoice, sources []*domain.InvoiceItem, last *domain.Invoice, items []*domain.InvoiceItem) error {
	earlier, err := repos.Invoices.ListLinked(ctx, original.ID, original.TenantID, domain.InvoiceTypePartial)
	if err != nil {
		return err
	}
	rest := netByRate(domain.InvoiceTotals(original, sources))
	for _, inv := range earlier {
		billed, err := repos.Items.ListByInvoice(ctx, inv.ID, inv.TenantID)
		if err != nil {
			return err
		}
		for rate, net := range netByRate(domain.InvoiceTotals(inv, billed)) {
			rest[rate] -= net
		}
	}
	for rate, target := range rest {
		alignGroup(last, items, rate, target, int64(len(earlier)+1))
	}
	return nil
}

func netByRate(totals domain.Totals) map[int64]int64 {
	nets := make(map[int64]int64, len(totals.Groups))
	for _, group := range totals.Groups {
		nets[group.Rate] = group.Net
	}
	return nets
}

// alignGroup verschiebt die größte Position eines Steuersatzes um wenige Cent, bis das Netto stimmt.
func alignGroup(inv *domain.Invoice, items []*domain.InvoiceItem, rate, target, tolerance int64) {
	const maxShift = 100 // ein hoher Gesamtrabatt braucht mehrere Cent je Cent Unterschied
	net := func() int64 { return netByRate(domain.InvoiceTotals(inv, items))[rate] }
	difference := target - net()
	if difference == 0 || difference > tolerance || -difference > tolerance {
		return
	}
	taxFree := inv.Kleinunternehmer || inv.IsReverseCharge
	var largest *domain.InvoiceItem
	for _, item := range items {
		if (taxFree || item.VatRate == rate) && (largest == nil || item.UnitPrice > largest.UnitPrice) {
			largest = item
		}
	}
	if largest == nil {
		return
	}
	price, step := largest.UnitPrice, int64(1)
	if difference < 0 {
		step = -1
	}
	for shift := int64(1); shift <= maxShift && price+shift*step >= 0; shift++ {
		largest.UnitPrice = price + shift*step
		if net() == target {
			return
		}
	}
	largest.UnitPrice = price
}
