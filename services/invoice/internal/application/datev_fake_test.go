package application

import (
	"context"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// datevStore hält nur, was der DATEV-Export liest und schreibt. Alle übrigen
// Methoden stammen aus den leeren Schnittstellen und dürfen nicht aufgerufen werden.
type datevStore struct {
	domain.InvoiceRepository
	invoices []*domain.Invoice
	payments []*domain.PaymentEntry
	items    map[uuid.UUID][]*domain.InvoiceItem
	settings *domain.DatevSettings
	accounts map[uuid.UUID]int64
}

type datevItems struct {
	domain.InvoiceItemRepository
	store *datevStore
}

type datevRepo struct{ store *datevStore }

type datevPayments struct {
	domain.PaymentRepository
	store *datevStore
}

func (r datevPayments) ListByPeriod(_ context.Context, _ uuid.UUID, from, to string) ([]*domain.PaymentEntry, error) {
	var result []*domain.PaymentEntry
	for _, payment := range r.store.payments {
		if payment.PaymentDate >= from && payment.PaymentDate <= to {
			result = append(result, payment)
		}
	}
	return result, nil
}

func newDatevStore() *datevStore {
	return &datevStore{items: map[uuid.UUID][]*domain.InvoiceItem{}, accounts: map[uuid.UUID]int64{}}
}

func (s *datevStore) Repos() domain.Repositories {
	return domain.Repositories{Invoices: s, Items: datevItems{store: s}, Datev: datevRepo{s}, Payments: datevPayments{store: s}}
}

func (s *datevStore) InTx(_ context.Context, fn func(domain.Repositories) error) error {
	return fn(s.Repos())
}

func (s *datevStore) List(_ context.Context, _ uuid.UUID, filter domain.InvoiceFilter) ([]*domain.Invoice, int64, error) {
	var result []*domain.Invoice
	for _, inv := range s.invoices {
		if inv.InvoiceDate >= filter.From && inv.InvoiceDate <= filter.To {
			result = append(result, inv)
		}
	}
	return result, int64(len(result)), nil
}

func (s *datevStore) GetByID(_ context.Context, id, _ uuid.UUID) (*domain.Invoice, error) {
	for _, inv := range s.invoices {
		if inv.ID == id {
			return inv, nil
		}
	}
	return nil, apperrors.ErrNotFound
}

func (r datevItems) ListByInvoice(_ context.Context, id, _ uuid.UUID) ([]*domain.InvoiceItem, error) {
	return r.store.items[id], nil
}

func (r datevRepo) GetSettings(context.Context, uuid.UUID) (*domain.DatevSettings, error) {
	if r.store.settings == nil {
		return nil, apperrors.ErrNotFound
	}
	settings := *r.store.settings
	settings.CollectiveAccount = r.store.accounts[domain.CollectiveCustomer]
	return &settings, nil
}

func (r datevRepo) GetSettingsForUpdate(ctx context.Context, tenantID uuid.UUID) (*domain.DatevSettings, error) {
	return r.GetSettings(ctx, tenantID)
}

func (r datevRepo) SaveSettings(_ context.Context, settings *domain.DatevSettings) error {
	saved := *settings
	r.store.settings = &saved
	return nil
}

func (r datevRepo) ListAccounts(context.Context, uuid.UUID) ([]*domain.DatevAccount, error) {
	var result []*domain.DatevAccount
	for customer, number := range r.store.accounts {
		result = append(result, &domain.DatevAccount{CustomerID: customer, AccountNumber: number})
	}
	return result, nil
}

func (r datevRepo) SaveAccount(_ context.Context, _ uuid.UUID, account domain.DatevAccount) error {
	r.store.accounts[account.CustomerID] = account.AccountNumber
	return nil
}

func (r datevRepo) RescaleAccounts(_ context.Context, _ uuid.UUID, from, to int) error {
	for customer, number := range r.store.accounts {
		r.store.accounts[customer], _ = domain.RescaleAccount(number, from, to)
	}
	return nil
}

func (r datevRepo) ListDebtors(context.Context, uuid.UUID) ([]*domain.DatevDebtor, error) {
	seen, result := map[uuid.UUID]bool{}, []*domain.DatevDebtor{}
	for i := len(r.store.invoices) - 1; i >= 0; i-- {
		inv := r.store.invoices[i]
		if inv.CustomerID == nil || seen[*inv.CustomerID] {
			continue
		}
		seen[*inv.CustomerID] = true
		debtor := &domain.DatevDebtor{CustomerID: *inv.CustomerID, CustomerName: inv.CustomerName}
		if number, ok := r.store.accounts[*inv.CustomerID]; ok {
			debtor.AccountNumber = &number
		}
		result = append(result, debtor)
	}
	return result, nil
}

// add legt eine abgeschlossene Rechnung mit Positionen (Netto in Cent, Satz) an.
func (s *datevStore) add(inv domain.Invoice, lines ...[2]int64) *domain.Invoice {
	inv.ID = uuid.New()
	if inv.Status == "" {
		inv.Status = domain.StatusFinalized
	}
	if inv.InvoiceType == "" {
		inv.InvoiceType = domain.InvoiceTypeInvoice
	}
	for _, line := range lines {
		s.items[inv.ID] = append(s.items[inv.ID], &domain.InvoiceItem{Quantity: domain.Whole(1), UnitPrice: line[0], VatRate: line[1]})
	}
	totals := domain.InvoiceTotals(&inv, s.items[inv.ID])
	inv.TotalNet, inv.TotalVat, inv.TotalGross = totals.Net, totals.Vat, totals.Gross
	s.invoices = append(s.invoices, &inv)
	return &inv
}

// reverse legt die Stornorechnung zu einer Rechnung an.
func (s *datevStore) reverse(original *domain.Invoice, number, date string) *domain.Invoice {
	original.Status = domain.StatusCancelled
	reversal := *original
	reversal.ID, reversal.InvoiceNumber, reversal.InvoiceDate = uuid.New(), number, date
	reversal.InvoiceType, reversal.Status, reversal.OriginalInvoiceID = domain.InvoiceTypeReversal, domain.StatusFinalized, &original.ID
	reversal.TotalNet, reversal.TotalVat, reversal.TotalGross = -original.TotalNet, -original.TotalVat, -original.TotalGross
	for _, item := range s.items[original.ID] {
		negative := *item
		negative.Quantity = negative.Quantity.Negated()
		s.items[reversal.ID] = append(s.items[reversal.ID], &negative)
	}
	s.invoices = append(s.invoices, &reversal)
	return &reversal
}
