package application

import (
	"bytes"
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// discountAccounts sind die Konten für gewährte Skonti nach "Kontenrahmen 2026" (DATEV
// Art.-Nr. 11174 SKR03, 11175 SKR04). Alle außer general rechnen die Umsatzsteuer selbst heraus.
type discountAccounts struct {
	full, reduced   int64 // 19 % und 7 % Umsatzsteuer
	reverseDomestic int64 // § 13b UStG, Leistungsempfänger schuldet die Steuer
	reverseEU       int64 // sonstige Leistung, steuerpflichtig im anderen EU-Land
	general         int64 // Erlösschmälerungen ohne Automatik
}

var discountByChart = map[string]discountAccounts{
	domain.ChartSKR03: {8736, 8731, 8741, 8742, 8700},
	domain.ChartSKR04: {4736, 4731, 4741, 4742, 4700},
}

func discountFor(inv *domain.Invoice, rate int64, chart string) revenueTarget {
	accounts := discountByChart[chart]
	switch {
	case inv.Kleinunternehmer:
		return revenueTarget{account: accounts.general}
	case inv.IsReverseCharge:
		switch inv.ReversePlace() {
		case domain.ReverseEU:
			return revenueTarget{account: accounts.reverseEU, euVatID: revenueFor(inv, rate, chart).euVatID}
		case domain.ReverseThirdCountry:
			return revenueTarget{account: accounts.general}
		}
		return revenueTarget{account: accounts.reverseDomestic}
	case rate == 1900:
		return revenueTarget{account: accounts.full}
	case rate == 700:
		return revenueTarget{account: accounts.reduced}
	default:
		return revenueTarget{account: accounts.general, review: true}
	}
}

// grantedDiscount ist eine Zahlung mit Skonto samt ihrer Rechnung.
type grantedDiscount struct {
	payment *domain.PaymentEntry
	invoice *domain.Invoice
}

// loadDiscounts liefert gewährtes und zurückgenommenes Skonto nach Zahltag: Erst dann mindert
// es Entgelt und Umsatzsteuer (§ 17 Abs. 1 UStG).
func (s *DatevService) loadDiscounts(ctx context.Context, tenantID uuid.UUID, req DatevExportRequest) ([]grantedDiscount, error) {
	repos := s.store.Repos()
	payments, err := repos.Payments.ListByPeriod(ctx, tenantID, req.FromDate, req.ToDate)
	if err != nil {
		return nil, err
	}
	var result []grantedDiscount
	for _, payment := range payments {
		if payment.Discount == 0 {
			continue
		}
		inv, err := repos.Invoices.GetByID(ctx, payment.InvoiceID, tenantID)
		if err != nil {
			return nil, err
		}
		result = append(result, grantedDiscount{payment, inv})
	}
	return result, nil
}

// bookDiscount bucht Skonto je Steuersatz im Haben des Debitors, eine Rücknahme im Soll.
func (s *DatevService) bookDiscount(ctx context.Context, buffer *bytes.Buffer, file *DatevFile, granted grantedDiscount, settings *domain.DatevSettings, account int64) error {
	inv := granted.invoice
	items, err := s.store.Repos().Items.ListByInvoice(ctx, inv.ID, inv.TenantID)
	if err != nil {
		return err
	}
	text := "Skonto zu "
	if granted.payment.Discount < 0 {
		text = "Storno Skonto zu "
	}
	for _, group := range domain.DiscountGroups(granted.payment.Discount, domain.InvoiceVatGroups(inv, items)) {
		if amount := group.Net + group.Vat; amount != 0 {
			writeGroup(buffer, file, settings, discountFor(inv, group.Rate, settings.ChartOfAccounts), group.Rate, datevBooking{amount: max(amount, -amount), debit: amount < 0,
				debtorAccount: account, date: granted.payment.PaymentDate, number: inv.InvoiceNumber, text: text + inv.InvoiceNumber + " " + inv.CustomerName})
		}
	}
	return nil
}

// writeGroup setzt das Gegenkonto ein und kennzeichnet unklare Konten zum Prüfen.
func writeGroup(buffer *bytes.Buffer, file *DatevFile, settings *domain.DatevSettings, target revenueTarget, rate int64, booking datevBooking) {
	booking.revenue, _ = domain.RescaleAccount(target.account, domain.MinAccountLength, settings.AccountLength)
	booking.euVatID = target.euVatID
	if target.review {
		booking.text = "PRÜFEN " + formatPercent(rate) + " USt: " + booking.text
		file.Review++
	}
	writeDatevBooking(buffer, booking)
	file.Bookings++
}
