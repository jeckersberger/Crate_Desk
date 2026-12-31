package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const creditNeedsInvoice = "Eine Gutschrift entsteht aus der Rechnung, die sie korrigiert. Bitte die Rechnung öffnen und „Gutschrift erstellen“ wählen."

// CreateCreditNote legt zu einer abgeschlossenen Rechnung eine Gutschrift als Entwurf an. Die
// Positionen lassen sich danach kürzen; ein zweiter Aufruf liefert denselben Entwurf.
func (s *InvoiceService) CreateCreditNote(ctx context.Context, originalID, tenantID uuid.UUID) (*domain.Invoice, error) {
	var credit *domain.Invoice
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		original, err := repos.Invoices.GetByIDForUpdate(ctx, originalID, tenantID)
		if err != nil {
			return err
		}
		if err := checkCreditable(ctx, repos, original); err != nil {
			return err
		}
		credits, err := repos.Invoices.ListLinked(ctx, originalID, tenantID, domain.InvoiceTypeCreditNote)
		if err != nil {
			return err
		}
		for _, existing := range credits {
			if existing.Status == domain.StatusDraft {
				credit = existing
				return nil
			}
		}
		rest, err := uncredited(ctx, repos, original, uuid.Nil)
		if err != nil {
			return err
		}
		credit = followUp(original, domain.InvoiceTypeCreditNote)
		if credit.PerformanceDate == "" {
			credit.PerformanceDate = original.InvoiceDate
		}
		items, err := creditItems(ctx, repos, original, credit, rest, len(credits) > 0)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return conflict("Zu %s ist bereits alles gutgeschrieben.", original.InvoiceNumber)
		}
		if err := settleTotals(ctx, repos, credit, items); err != nil {
			return err
		}
		return insertDraft(ctx, repos, credit, items)
	})
	if err != nil {
		return nil, err
	}
	return credit, nil
}

func checkCreditable(ctx context.Context, repos domain.Repositories, original *domain.Invoice) error {
	if !original.CanCredit() {
		return conflict("Eine Gutschrift ist nur zu einer abgeschlossenen, nicht stornierten Rechnung möglich.")
	}
	return refuseDeducted(ctx, repos, original)
}

// creditItems schlägt alle Positionen vor. Ist schon etwas gutgeschrieben, abgezogen oder Skonto gewährt, bleibt
// je Steuersatz eine Zeile mit dem Rest.
func creditItems(ctx context.Context, repos domain.Repositories, original, credit *domain.Invoice, rest map[int64]domain.VatGroup, credited bool) ([]*domain.InvoiceItem, error) {
	sources, err := repos.Items.ListByInvoice(ctx, original.ID, original.TenantID)
	if err != nil {
		return nil, err
	}
	service, w := domain.ServiceTotals(original, sources), inLanguage(credit.Language)
	if !credited && original.AmountDiscounted == 0 && service.Net == original.TotalNet && service.Vat == original.TotalVat {
		credit.DiscountPct = original.DiscountPct
		return copyItems(sources, credit.ID), nil
	}
	var items []*domain.InvoiceItem
	for _, group := range domain.SortedGroups(rest) {
		if group.Net <= 0 {
			continue
		}
		items = append(items, &domain.InvoiceItem{ID: uuid.New(), TenantID: credit.TenantID, InvoiceID: credit.ID, Quantity: domain.Whole(1), Unit: "pauschal",
			Description: w.sayf("Restbetrag zu %s %s", w.say(invoiceTitle(original.InvoiceType)), original.InvoiceNumber), UnitPrice: group.Net, VatRate: group.Rate, Position: len(items) + 1})
	}
	return items, nil
}

// uncredited liefert je Steuersatz, was von einer Rechnung noch gutgeschrieben werden kann. Der
// Beleg except zählt nicht mit, damit ein Entwurf sich nicht selbst sperrt.
func uncredited(ctx context.Context, repos domain.Repositories, original *domain.Invoice, except uuid.UUID) (map[int64]domain.VatGroup, error) {
	items, err := repos.Items.ListByInvoice(ctx, original.ID, original.TenantID)
	if err != nil {
		return nil, err
	}
	rest, billed := map[int64]domain.VatGroup{}, domain.InvoiceVatGroups(original, items)
	for _, group := range billed {
		rest[group.Rate] = group
	}
	// Gewährtes Skonto hat das Entgelt schon gemindert und ist nicht noch einmal gutzuschreiben.
	for _, group := range domain.DiscountGroups(original.AmountDiscounted, billed) {
		left := rest[group.Rate]
		rest[group.Rate] = domain.VatGroup{Rate: group.Rate, Net: left.Net - group.Net, Vat: left.Vat - group.Vat}
	}
	credits, err := repos.Invoices.ListLinked(ctx, original.ID, original.TenantID, domain.InvoiceTypeCreditNote)
	if err != nil {
		return nil, err
	}
	for _, credit := range credits {
		if credit.ID == except {
			continue
		}
		if items, err = repos.Items.ListByInvoice(ctx, credit.ID, credit.TenantID); err != nil {
			return nil, err
		}
		for _, group := range domain.InvoiceVatGroups(credit, items) {
			left := rest[group.Rate]
			rest[group.Rate] = domain.VatGroup{Rate: group.Rate, Net: left.Net - group.Net, Vat: left.Vat - group.Vat}
		}
	}
	return rest, nil
}

// settleTotals berechnet die Summen eines Entwurfs. Bei einer Gutschrift prüft es zusätzlich, dass
// sie den noch nicht gutgeschriebenen Teil der Rechnung nicht übersteigt.
func settleTotals(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, items []*domain.InvoiceItem) error {
	if inv.InvoiceType != domain.InvoiceTypeCreditNote || inv.OriginalInvoiceID == nil {
		return applyInvoiceTotals(inv, items)
	}
	original, err := repos.Invoices.GetByID(ctx, *inv.OriginalInvoiceID, inv.TenantID)
	if err != nil {
		return err
	}
	if inv.TaxRule() != original.TaxRule() {
		return badRequest("Die Gutschrift muss dieselbe Steuerregel haben wie %s.", original.InvoiceNumber)
	}
	rest, err := uncredited(ctx, repos, original, inv.ID)
	if err != nil {
		return err
	}
	inv.Deductions = nil
	var rounding []domain.VatGroup
	for _, group := range domain.InvoiceTotals(inv, items).Groups {
		left := rest[group.Rate]
		if group.Net > left.Net {
			return conflict("Zu %s sind mit %s USt. höchstens noch %s netto gutzuschreiben, eingetragen sind %s.",
				original.InvoiceNumber, formatPercent(group.Rate), centsToEur(max(left.Net, 0)), centsToEur(group.Net))
		}
		// Mehrere Gutschriften runden die Steuer einzeln. Der Cent Unterschied wird ausgeglichen, damit
		// alle zusammen genau die Steuer der Rechnung ergeben und nie mehr.
		if difference := group.Vat - left.Vat; difference > 0 || group.Net == left.Net && difference != 0 {
			rounding = append(rounding, domain.VatGroup{Rate: group.Rate, Vat: difference})
		}
	}
	if len(rounding) > 0 {
		inv.Deductions = []domain.Deduction{{InvoiceType: domain.DeductionRounding, Groups: rounding}}
	}
	return applyInvoiceTotals(inv, items)
}

// credit schreibt eine Gutschrift (oder ihr Storno mit negativem Betrag) auf der Rechnung fort.
func credit(ctx context.Context, repos domain.Repositories, original *domain.Invoice, amount int64) error {
	original.AmountCredited += amount
	switch {
	case original.Remaining() <= 0:
		original.Status = domain.StatusPaid
	case original.Status == domain.StatusPaid:
		original.Status = statusAfterReversal(original)
	}
	return repos.Invoices.UpdateCredited(ctx, original.ID, original.TenantID, original.AmountCredited, original.Status)
}

// lockCredited sperrt bei Gutschriften die korrigierte Rechnung und prüft, ob sie noch gilt.
func lockCredited(ctx context.Context, repos domain.Repositories, inv *domain.Invoice) (*domain.Invoice, error) {
	if inv.InvoiceType != domain.InvoiceTypeCreditNote {
		return nil, nil
	}
	if inv.OriginalInvoiceID == nil {
		return nil, badRequest("%s", creditNeedsInvoice)
	}
	original, err := repos.Invoices.GetByIDForUpdate(ctx, *inv.OriginalInvoiceID, inv.TenantID)
	if err != nil {
		return nil, err
	}
	return original, checkCreditable(ctx, repos, original)
}

// refuseCredited verhindert, dass ein Storno zusätzlich zu Gutschriften mehr als die Rechnung aufhebt.
func refuseCredited(ctx context.Context, repos domain.Repositories, inv *domain.Invoice) error {
	credits, err := repos.Invoices.ListLinked(ctx, inv.ID, inv.TenantID, domain.InvoiceTypeCreditNote)
	if err != nil {
		return err
	}
	for _, note := range credits {
		if note.Status != domain.StatusDraft {
			return conflict("Zu dieser Rechnung gibt es die Gutschrift %s. Bitte zuerst die Gutschrift stornieren oder den Rest ebenfalls gutschreiben.", note.InvoiceNumber)
		}
	}
	return nil
}
