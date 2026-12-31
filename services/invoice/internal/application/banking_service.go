package application

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// ConfirmMatchRequest ordnet eine Bankbuchung einer Rechnung zu.
type ConfirmMatchRequest struct {
	TransactionID uuid.UUID `json:"transaction_id"`
	InvoiceID     uuid.UUID `json:"invoice_id"`
	// AcceptDiscount gewährt Skonto auch nach Ablauf der Frist.
	AcceptDiscount bool `json:"accept_discount"`
}

// ConfirmMatchResult nennt den gebuchten Betrag und einen möglichen Überschuss in Cent.
type ConfirmMatchResult struct {
	Status        string `json:"status"`
	PaymentAmount int64  `json:"payment_amount"`
	Excess        int64  `json:"excess"`
	Discount      int64  `json:"discount"` // gewährtes Skonto
	InvoiceStatus string `json:"invoice_status"`
}

// BankingService enthält Bankimport und Zahlungsabgleich.
type BankingService struct {
	store  domain.Store
	logger zerolog.Logger
}

// NewBankingService erzeugt den Dienst.
func NewBankingService(store domain.Store, logger zerolog.Logger) *BankingService {
	return &BankingService{store: store, logger: logger.With().Str("service", "banking").Logger()}
}

// AutoMatch schlägt für offene Eingänge passende Rechnungen vor. Gebucht wird
// erst nach Bestätigung; jede Rechnung wird nur einmal vorgeschlagen.
func (s *BankingService) AutoMatch(ctx context.Context, tenantID uuid.UUID) (int, error) {
	matched := 0
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		open := false
		transactions, err := repos.Bank.List(ctx, tenantID, &open, maxTransactions)
		if err != nil {
			return err
		}
		invoices, err := listAllOpen(ctx, repos, tenantID)
		if err != nil {
			return err
		}
		used := map[uuid.UUID]bool{}
		for _, step := range matchSteps {
			for _, tx := range transactions {
				if tx.Amount <= 0 || tx.Currency != "EUR" || used[tx.ID] {
					continue
				}
				inv := findMatch(tx, invoices, used, step.rule)
				if inv == nil {
					continue
				}
				if err := repos.Bank.UpdateMatch(ctx, tx.ID, tenantID, &inv.ID, step.confidence); err != nil {
					return err
				}
				used[tx.ID], used[inv.ID] = true, true
				matched++
			}
		}
		// Überholte Vorschläge entfernen, etwa weil die Rechnung inzwischen bezahlt ist.
		for _, tx := range transactions {
			if !used[tx.ID] && tx.MatchedInvoiceID != nil {
				if err := repos.Bank.UpdateMatch(ctx, tx.ID, tenantID, nil, "none"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return matched, err
}

const maxTransactions = 5000

func listAllOpen(ctx context.Context, repos domain.Repositories, tenantID uuid.UUID) ([]*domain.Invoice, error) {
	invoices, _, err := repos.Invoices.List(ctx, tenantID, domain.InvoiceFilter{Page: 1, PerPage: 10_000, Status: "open", Today: Today()})
	return invoices, err
}

// normalize entfernt alles außer Buchstaben und Ziffern, damit "RE 2026-00001"
// und "RE202600001" gleich behandelt werden.
func normalize(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, value)
}

type matchRule int

const (
	matchNumberAndAmount matchRule = iota
	matchNumber
	matchAmountAndName
	matchAmountOrPart
)

// matchSteps ordnet die Regeln nach Aussagekraft. Eine genannte Rechnungsnummer
// zählt mehr als ein zufällig gleicher Betrag einer anderen Rechnung.
var matchSteps = []struct {
	rule       matchRule
	confidence string
}{
	{matchNumberAndAmount, "high"},
	{matchNumber, "medium"},
	{matchAmountAndName, "medium"},
	{matchAmountOrPart, "low"},
}

func findMatch(tx *domain.BankTransaction, invoices []*domain.Invoice, used map[uuid.UUID]bool, rule matchRule) *domain.Invoice {
	reference, counterparty := normalize(tx.Reference), normalize(tx.CounterpartyName)
	var candidate *domain.Invoice
	for _, inv := range invoices {
		if used[inv.ID] {
			continue
		}
		number, customer := normalize(inv.InvoiceNumber), normalize(inv.CustomerName)
		byNumber := number != "" && strings.Contains(reference, number)
		byName := len(customer) >= 4 && len(counterparty) >= 4 && (strings.Contains(counterparty, customer) || strings.Contains(customer, counterparty))
		byAmount := tx.Amount == inv.Remaining() || paidWithDiscount(tx, inv)
		var hit bool
		switch rule {
		case matchNumberAndAmount:
			hit = byNumber && byAmount
		case matchNumber:
			hit = byNumber
		case matchAmountAndName:
			hit = byAmount && byName
		default:
			hit = byAmount || byName && tx.Amount < inv.Remaining()
		}
		if !hit {
			continue
		}
		if candidate != nil {
			return nil // mehrdeutig, lieber keinen Vorschlag
		}
		candidate = inv
	}
	return candidate
}

// paidWithDiscount meldet, ob der Betrag genau der offenen Forderung nach Skonto entspricht.
func paidWithDiscount(tx *domain.BankTransaction, inv *domain.Invoice) bool {
	discount := inv.CashDiscountAmount()
	return discount > 0 && tx.Amount == inv.Remaining()-discount
}

// ConfirmMatch bucht den Zahlungseingang auf die Rechnung und schließt die
// Bankbuchung ab. Beide Zeilen sind gesperrt, eine zweite Buchung ist unmöglich.
func (s *BankingService) ConfirmMatch(ctx context.Context, tenantID uuid.UUID, req ConfirmMatchRequest) (*ConfirmMatchResult, error) {
	var result *ConfirmMatchResult
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		tx, err := repos.Bank.GetForUpdate(ctx, req.TransactionID, tenantID)
		if err != nil {
			return err
		}
		if tx.MatchConfidence == domain.MatchConfirmed {
			return conflict("Diese Bankbuchung ist bereits zugeordnet.")
		}
		if tx.Amount <= 0 || tx.Currency != "EUR" {
			return badRequest("Nur Zahlungseingänge in Euro können zugeordnet werden.")
		}
		inv, err := repos.Invoices.GetByIDForUpdate(ctx, req.InvoiceID, tenantID)
		if err != nil {
			return err
		}
		if !inv.IsOpen() {
			return conflict("Die Rechnung ist nicht mehr offen.")
		}
		amount := min(tx.Amount, inv.Remaining())
		discount := int64(0)
		if paidWithDiscount(tx, inv) && (req.AcceptDiscount || tx.BookingDate <= inv.CashDiscountUntil()) {
			discount = inv.CashDiscountAmount()
		}
		reference := fmt.Sprintf("Bankbuchung vom %s: %s", formatDate(tx.BookingDate), tx.Reference)
		if runes := []rune(reference); len(runes) > maxShortLength {
			reference = string(runes[:maxShortLength])
		}
		if _, err := recordPayment(ctx, repos, inv, AddPaymentRequest{Amount: amount, Discount: discount, PaymentDate: tx.BookingDate, PaymentMethod: "bank_transfer", Reference: reference, bankTransactionID: &tx.ID}); err != nil {
			return err
		}
		result = &ConfirmMatchResult{Status: domain.MatchConfirmed, PaymentAmount: amount, Excess: tx.Amount - amount, Discount: discount, InvoiceStatus: inv.Status}
		return repos.Bank.UpdateMatch(ctx, tx.ID, tenantID, &inv.ID, domain.MatchConfirmed)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListTransactions liefert Bankbuchungen; matched=true nur bestätigte.
func (s *BankingService) ListTransactions(ctx context.Context, tenantID uuid.UUID, matched *bool) ([]*domain.BankTransaction, error) {
	return s.store.Repos().Bank.List(ctx, tenantID, matched, maxTransactions)
}
