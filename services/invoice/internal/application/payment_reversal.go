package application

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// ReversePayment bucht eine Zahlung durch eine Gegenbuchung aus. Die ursprüngliche
// Zahlung bleibt stehen. Bei einer offenen oder bezahlten Rechnung ist das eine
// Korrektur: Der Betrag wird wieder offen und die Bankbuchung wieder frei. Bei
// einer stornierten Rechnung ist es die Rückzahlung an den Kunden.
//
// Eine Korrektur gilt zum Tag der falschen Zahlung, denn das Geld ist nie geflossen;
// wann sie gebucht wurde, steht in created_at. Eine Rückzahlung gilt an dem Tag, an
// dem das Geld zurückging (refundDate, ohne Angabe heute).
func (s *InvoiceService) ReversePayment(ctx context.Context, invoiceID, paymentID, tenantID uuid.UUID, reason, refundDate string) (*domain.Payment, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, badRequest("Bitte einen Grund angeben.")
	}
	if err := validateLength("Der Grund", reason, maxShortLength); err != nil {
		return nil, err
	}
	if refundDate == "" {
		refundDate = Today()
	}
	if err := validateDate("Das Rückzahlungsdatum", refundDate, true); err != nil {
		return nil, err
	}
	if refundDate > Today() {
		return nil, badRequest("Das Rückzahlungsdatum darf nicht in der Zukunft liegen.")
	}
	var reversal *domain.Payment
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		payment, err := repos.Payments.GetByID(ctx, paymentID, invoiceID, tenantID)
		if err != nil {
			return err
		}
		if payment.PaymentMethod == domain.PaymentMethodDeposit {
			return conflict("Diese Zahlung stammt aus einer Kaution. Bitte die Verrechnung bei der Kaution im Projekt stornieren.")
		}
		reversal, err = reversePayment(ctx, repos, invoiceID, paymentID, tenantID, reason, refundDate)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("invoice_id", invoiceID.String()).Str("payment_id", paymentID.String()).Msg("payment reversed")
	return reversal, nil
}

// reversePayment bucht die Gegenbuchung innerhalb einer Transaktion.
func reversePayment(ctx context.Context, repos domain.Repositories, invoiceID, paymentID, tenantID uuid.UUID, reason, refundDate string) (*domain.Payment, error) {
	payment, err := repos.Payments.GetByID(ctx, paymentID, invoiceID, tenantID)
	if err != nil {
		return nil, err
	}
	// Gleiche Reihenfolge der Sperren wie beim Bankabgleich: erst Bankbuchung, dann Rechnung.
	if payment.BankTransactionID != nil {
		if _, err := repos.Bank.GetForUpdate(ctx, *payment.BankTransactionID, tenantID); err != nil {
			return nil, err
		}
	}
	inv, err := repos.Invoices.GetByIDForUpdate(ctx, invoiceID, tenantID)
	if err != nil {
		return nil, err
	}
	// Erst unter der Sperre steht fest, ob es schon eine Gegenbuchung gibt.
	if payment, err = repos.Payments.GetByID(ctx, paymentID, invoiceID, tenantID); err != nil {
		return nil, err
	}
	if payment.Amount <= 0 || payment.ReversesPaymentID != nil {
		return nil, conflict("Eine Gegenbuchung kann nicht storniert werden. Bitte die Zahlung neu erfassen.")
	}
	if payment.Reversed {
		return nil, conflict("Diese Zahlung wurde bereits storniert.")
	}
	date := payment.PaymentDate
	if inv.Status == domain.StatusCancelled {
		if date = refundDate; date < payment.PaymentDate {
			return nil, badRequest("Die Rückzahlung kann nicht vor der Zahlung liegen.")
		}
	}
	reversal := &domain.Payment{ID: uuid.New(), TenantID: tenantID, InvoiceID: invoiceID, Amount: -payment.Amount, Discount: -payment.Discount, DiscountVat: -payment.DiscountVat,
		PaymentDate: date, PaymentMethod: payment.PaymentMethod, Reference: reason, ReversesPaymentID: &payment.ID}
	if err := repos.Payments.Create(ctx, reversal); err != nil {
		return nil, err
	}
	inv.AmountPaid -= payment.Amount
	inv.AmountDiscounted -= payment.Discount
	if inv.Status == domain.StatusCancelled {
		return reversal, repos.Invoices.UpdatePaid(ctx, inv)
	}
	if payment.BankTransactionID != nil {
		if err := repos.Bank.UpdateMatch(ctx, *payment.BankTransactionID, tenantID, nil, "none"); err != nil {
			return nil, err
		}
	}
	inv.Status = statusAfterReversal(inv)
	return reversal, repos.Invoices.UpdatePaid(ctx, inv)
}

func statusAfterReversal(inv *domain.Invoice) string {
	switch {
	case inv.Remaining() <= 0:
		return domain.StatusPaid // der Rest ist gutgeschrieben
	case inv.AmountPaid > 0:
		return domain.StatusPartialPaid
	case inv.SentAt != nil:
		return domain.StatusSent
	}
	return domain.StatusFinalized
}
