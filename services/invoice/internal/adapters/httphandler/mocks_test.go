package httphandler_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// memoryStore hält alle Daten im Speicher. InTx stellt bei Fehlern den alten
// Stand wieder her, damit Tests auch das Zurückrollen prüfen können.
type memoryStore struct {
	memoryData
	layouts memoryLayouts
}

type memoryData struct {
	invoices   map[uuid.UUID]domain.Invoice
	items      map[uuid.UUID]domain.InvoiceItem
	payments   map[uuid.UUID]domain.Payment
	quotes     map[uuid.UUID]domain.Quote
	quoteItems map[uuid.UUID]domain.QuoteItem
	dunning    map[uuid.UUID]domain.DunningEntry
	bank       map[uuid.UUID]domain.BankTransaction
	configs    map[uuid.UUID]domain.DunningConfig
	datev      map[uuid.UUID]domain.DatevSettings
	accounts   map[[2]uuid.UUID]int64
	sequences  map[string]int64
}

func newMemoryStore() *memoryStore {
	return &memoryStore{layouts: newMemoryLayouts(), memoryData: memoryData{
		invoices: map[uuid.UUID]domain.Invoice{}, items: map[uuid.UUID]domain.InvoiceItem{}, payments: map[uuid.UUID]domain.Payment{},
		quotes: map[uuid.UUID]domain.Quote{}, quoteItems: map[uuid.UUID]domain.QuoteItem{}, dunning: map[uuid.UUID]domain.DunningEntry{},
		bank: map[uuid.UUID]domain.BankTransaction{}, configs: map[uuid.UUID]domain.DunningConfig{}, datev: map[uuid.UUID]domain.DatevSettings{}, accounts: map[[2]uuid.UUID]int64{}, sequences: map[string]int64{},
	}}
}

func (s *memoryStore) Repos() domain.Repositories {
	return domain.Repositories{Invoices: memInvoices{s}, Items: memItems{s}, Sequences: memSequences{s}, Payments: memPayments{s},
		Quotes: memQuotes{s}, QuoteItems: memQuoteItems{s}, Dunning: memDunning{s}, Bank: memBank{s}, Datev: memDatev{s},
		Layouts: memLayouts{s}, Documents: memDocuments{s}, Reports: memReports{}}
}

func (s *memoryStore) InTx(_ context.Context, fn func(domain.Repositories) error) error {
	backup := memoryData{maps.Clone(s.invoices), maps.Clone(s.items), maps.Clone(s.payments), maps.Clone(s.quotes),
		maps.Clone(s.quoteItems), maps.Clone(s.dunning), maps.Clone(s.bank), maps.Clone(s.configs), maps.Clone(s.datev), maps.Clone(s.accounts), maps.Clone(s.sequences)}
	if err := fn(s.Repos()); err != nil {
		s.memoryData = backup
		return err
	}
	return nil
}

func find[T any](rows map[uuid.UUID]T, id uuid.UUID, ok func(T) bool) (*T, error) {
	row, exists := rows[id]
	if !exists || !ok(row) {
		return nil, apperrors.ErrNotFound
	}
	return &row, nil
}

func filter[T any](rows map[uuid.UUID]T, ok func(T) bool) []*T {
	result := []*T{}
	for _, row := range rows {
		if ok(row) {
			result = append(result, &row)
		}
	}
	return result
}

type memInvoices struct{ s *memoryStore }

func (r memInvoices) Create(_ context.Context, inv *domain.Invoice) error {
	r.s.invoices[inv.ID] = *inv
	return nil
}
func (r memInvoices) GetByID(_ context.Context, id, tenant uuid.UUID) (*domain.Invoice, error) {
	return find(r.s.invoices, id, func(i domain.Invoice) bool { return i.TenantID == tenant })
}
func (r memInvoices) GetByIDForUpdate(ctx context.Context, id, tenant uuid.UUID) (*domain.Invoice, error) {
	return r.GetByID(ctx, id, tenant)
}
func (r memInvoices) List(_ context.Context, tenant uuid.UUID, f domain.InvoiceFilter) ([]*domain.Invoice, int64, error) {
	rows := filter(r.s.invoices, func(i domain.Invoice) bool {
		status := f.Status == "" || i.Status == f.Status || f.Status == "open" && i.IsOpen() || f.Status == "overdue" && i.IsOpen() && i.DueDate < f.Today
		return i.TenantID == tenant && status && (f.ProjectID == nil || i.ProjectID != nil && *i.ProjectID == *f.ProjectID) &&
			(f.From == "" || i.InvoiceDate >= f.From) && (f.To == "" || i.InvoiceDate <= f.To) &&
			(f.Query == "" || strings.Contains(i.InvoiceNumber+i.CustomerName, f.Query))
	})
	return rows, int64(len(rows)), nil
}
func (r memInvoices) Update(ctx context.Context, inv *domain.Invoice) error {
	return r.change(inv.ID, inv.TenantID, func(i *domain.Invoice) { *i = *inv })
}
func (r memInvoices) change(id, tenant uuid.UUID, fn func(*domain.Invoice)) error {
	inv, err := r.GetByID(context.Background(), id, tenant)
	if err != nil {
		return err
	}
	fn(inv)
	r.s.invoices[id] = *inv
	return nil
}
func (r memInvoices) Delete(_ context.Context, id, _ uuid.UUID) error {
	delete(r.s.invoices, id)
	return nil
}
func (r memInvoices) MarkSent(_ context.Context, id, tenant uuid.UUID) error {
	return r.change(id, tenant, func(i *domain.Invoice) {
		now := time.Now()
		i.SentAt = &now
		if i.Status == domain.StatusFinalized {
			i.Status = domain.StatusSent
		}
	})
}
func (r memInvoices) EInvoiceXML(ctx context.Context, id, tenant uuid.UUID) ([]byte, error) {
	inv, err := r.GetByID(ctx, id, tenant)
	if err != nil {
		return nil, err
	}
	return inv.EInvoiceXML, nil
}
func (r memInvoices) UpdateStatus(_ context.Context, id, tenant uuid.UUID, status string) error {
	return r.change(id, tenant, func(i *domain.Invoice) { i.Status = status })
}
func (r memInvoices) UpdatePaid(_ context.Context, inv *domain.Invoice) error {
	return r.change(inv.ID, inv.TenantID, func(i *domain.Invoice) {
		i.AmountPaid, i.AmountDiscounted, i.Status = inv.AmountPaid, inv.AmountDiscounted, inv.Status
	})
}
func (r memInvoices) LockChain(context.Context, uuid.UUID) error { return nil }
func (r memInvoices) GetLastHash(_ context.Context, tenant uuid.UUID) (string, time.Time, error) {
	last := domain.Invoice{}
	at := time.Time{}
	for _, inv := range r.s.invoices {
		if inv.TenantID == tenant && inv.Hash != "" && inv.FinalizedAt.After(at) {
			last, at = inv, *inv.FinalizedAt
		}
	}
	return last.Hash, at, nil
}
func (r memInvoices) SumPartialPercentage(_ context.Context, original, tenant uuid.UUID) (int, error) {
	sum := 0
	for _, inv := range r.s.invoices {
		if inv.TenantID == tenant && inv.InvoiceType == domain.InvoiceTypePartial && inv.OriginalInvoiceID != nil && *inv.OriginalInvoiceID == original && inv.Status != domain.StatusCancelled {
			sum += *inv.PartialPercentage
		}
	}
	return sum, nil
}
func (r memInvoices) UpdateCredited(_ context.Context, id, tenant uuid.UUID, amount int64, status string) error {
	return r.change(id, tenant, func(i *domain.Invoice) { i.AmountCredited, i.Status = amount, status })
}
func (r memInvoices) sorted(ok func(domain.Invoice) bool) []*domain.Invoice {
	rows := filter(r.s.invoices, ok)
	slices.SortFunc(rows, func(a, b *domain.Invoice) int {
		return strings.Compare(a.InvoiceDate+a.InvoiceNumber, b.InvoiceDate+b.InvoiceNumber)
	})
	return rows
}
func (r memInvoices) ListLinked(_ context.Context, original, tenant uuid.UUID, kind string) ([]*domain.Invoice, error) {
	return r.sorted(func(i domain.Invoice) bool {
		return i.TenantID == tenant && i.InvoiceType == kind && i.OriginalInvoiceID != nil && *i.OriginalInvoiceID == original && i.Status != domain.StatusCancelled
	}), nil
}

func deducts(final domain.Invoice, id uuid.UUID) bool {
	return final.InvoiceType == domain.InvoiceTypeFinal && slices.ContainsFunc(final.Deductions, func(d domain.Deduction) bool { return d.InvoiceID != nil && *d.InvoiceID == id })
}

func (r memInvoices) ListOpenAdvances(_ context.Context, inv *domain.Invoice) ([]*domain.Invoice, error) {
	base := inv.ID
	if inv.OriginalInvoiceID != nil {
		base = *inv.OriginalInvoiceID
	}
	return r.sorted(func(i domain.Invoice) bool {
		advance := i.InvoiceType == domain.InvoiceTypePartial || i.InvoiceType == domain.InvoiceTypeAdvance
		own := i.OriginalInvoiceID != nil && *i.OriginalInvoiceID == base
		project := i.ProjectID != nil && inv.ProjectID != nil && *i.ProjectID == *inv.ProjectID && i.CustomerName == inv.CustomerName
		if i.TenantID != inv.TenantID || !advance || i.Status == domain.StatusDraft || i.Status == domain.StatusCancelled || !own && !project {
			return false
		}
		for _, final := range r.s.invoices {
			if final.ID != inv.ID && final.Status != domain.StatusCancelled && deducts(final, i.ID) {
				return false
			}
		}
		return true
	}), nil
}
func (r memInvoices) DeductedIn(_ context.Context, id, tenant uuid.UUID) (*domain.Invoice, error) {
	for _, final := range r.sorted(func(i domain.Invoice) bool {
		return i.TenantID == tenant && i.Status != domain.StatusDraft && i.Status != domain.StatusCancelled && deducts(i, id)
	}) {
		return final, nil
	}
	return nil, nil
}
func (r memInvoices) ListRelated(_ context.Context, id, tenant uuid.UUID) ([]*domain.Invoice, error) {
	self := r.s.invoices[id]
	return r.sorted(func(i domain.Invoice) bool {
		return i.TenantID == tenant && i.ID != id && (i.OriginalInvoiceID != nil && *i.OriginalInvoiceID == id || self.OriginalInvoiceID != nil && *self.OriginalInvoiceID == i.ID || deducts(self, i.ID) || deducts(i, id))
	}), nil
}
func (r memInvoices) Stats(_ context.Context, _ uuid.UUID, f domain.StatsFilter) (*domain.InvoiceStats, error) {
	return &domain.InvoiceStats{From: f.From, To: f.To}, nil
}

type memItems struct{ s *memoryStore }

func (r memItems) Create(_ context.Context, item *domain.InvoiceItem) error {
	r.s.items[item.ID] = *item
	return nil
}
func (r memItems) ListByInvoice(_ context.Context, id, tenant uuid.UUID) ([]*domain.InvoiceItem, error) {
	rows := filter(r.s.items, func(i domain.InvoiceItem) bool { return i.InvoiceID == id && i.TenantID == tenant })
	slices.SortFunc(rows, func(a, b *domain.InvoiceItem) int { return a.Position - b.Position })
	return rows, nil
}
func (r memItems) Delete(_ context.Context, id, invoice, tenant uuid.UUID) error {
	if _, err := find(r.s.items, id, func(i domain.InvoiceItem) bool { return i.InvoiceID == invoice && i.TenantID == tenant }); err != nil {
		return err
	}
	delete(r.s.items, id)
	return nil
}
func (r memItems) DeleteAllByInvoice(_ context.Context, id, _ uuid.UUID) error {
	maps.DeleteFunc(r.s.items, func(_ uuid.UUID, i domain.InvoiceItem) bool { return i.InvoiceID == id })
	return nil
}

type memSequences struct{ s *memoryStore }

func (r memSequences) NextNumber(_ context.Context, tenant uuid.UUID, prefix string, _ int) (int64, error) {
	r.s.sequences[tenant.String()+prefix]++
	return r.s.sequences[tenant.String()+prefix], nil
}

type memPayments struct{ s *memoryStore }

func (r memPayments) Create(_ context.Context, p *domain.Payment) error {
	r.s.payments[p.ID] = *p
	return nil
}
func (r memPayments) GetByID(_ context.Context, id, invoiceID, tenant uuid.UUID) (*domain.Payment, error) {
	p, ok := r.s.payments[id]
	if !ok || p.InvoiceID != invoiceID || p.TenantID != tenant {
		return nil, apperrors.ErrNotFound
	}
	return &p, nil
}
func (r memPayments) ListByInvoice(_ context.Context, id, tenant uuid.UUID) ([]*domain.Payment, error) {
	return filter(r.s.payments, func(p domain.Payment) bool { return p.InvoiceID == id && p.TenantID == tenant }), nil
}

func (r memPayments) ListByPeriod(_ context.Context, tenant uuid.UUID, from, to string) ([]*domain.PaymentEntry, error) {
	entries := []*domain.PaymentEntry{}
	for _, p := range filter(r.s.payments, func(p domain.Payment) bool {
		return p.TenantID == tenant && p.PaymentDate >= from && p.PaymentDate <= to
	}) {
		entries = append(entries, &domain.PaymentEntry{Payment: *p, InvoiceNumber: r.s.invoices[p.InvoiceID].InvoiceNumber})
	}
	return entries, nil
}

type memQuotes struct{ s *memoryStore }

func (r memQuotes) Create(_ context.Context, q *domain.Quote) error {
	r.s.quotes[q.ID] = *q
	return nil
}
func (r memQuotes) FindByShopOrder(_ context.Context, tenant, order uuid.UUID) (*domain.Quote, error) {
	rows := filter(r.s.quotes, func(q domain.Quote) bool {
		return q.TenantID == tenant && q.ShopOrderID != nil && *q.ShopOrderID == order
	})
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

func (r memQuotes) GetByID(_ context.Context, id, tenant uuid.UUID) (*domain.Quote, error) {
	return find(r.s.quotes, id, func(q domain.Quote) bool { return q.TenantID == tenant })
}
func (r memQuotes) GetByIDForUpdate(ctx context.Context, id, tenant uuid.UUID) (*domain.Quote, error) {
	return r.GetByID(ctx, id, tenant)
}
func (r memQuotes) GetByPublicToken(_ context.Context, token string) (*domain.Quote, error) {
	rows := filter(r.s.quotes, func(q domain.Quote) bool { return q.PublicToken == token })
	if len(rows) == 0 {
		return nil, apperrors.ErrNotFound
	}
	return rows[0], nil
}
func (r memQuotes) List(_ context.Context, tenant uuid.UUID, f domain.QuoteFilter) ([]*domain.Quote, int64, error) {
	rows := filter(r.s.quotes, func(q domain.Quote) bool { return q.TenantID == tenant && (f.Status == "" || q.Status == f.Status) })
	return rows, int64(len(rows)), nil
}
func (r memQuotes) Update(_ context.Context, q *domain.Quote) error {
	r.s.quotes[q.ID] = *q
	return nil
}
func (r memQuotes) Delete(_ context.Context, id, _ uuid.UUID) error {
	delete(r.s.quotes, id)
	return nil
}
func (r memQuotes) ExpireSent(_ context.Context, tenant uuid.UUID, today string) error {
	for id, q := range r.s.quotes {
		if q.TenantID == tenant && q.Status == domain.QuoteStatusSent && q.ValidUntil < today {
			q.Status = domain.QuoteStatusExpired
			r.s.quotes[id] = q
		}
	}
	return nil
}
func (r memQuotes) Respond(ctx context.Context, token, response, message, today string) (bool, error) {
	q, err := r.GetByPublicToken(ctx, token)
	if err != nil || q.Status != domain.QuoteStatusSent || q.CustomerResponse != "" || q.ValidUntil < today {
		return false, nil
	}
	now := time.Now()
	q.Status, q.CustomerResponse, q.CustomerResponseMessage, q.CustomerResponseAt = response, response, message, &now
	r.s.quotes[q.ID] = *q
	return true, nil
}
func (r memQuotes) ClearConversion(_ context.Context, invoice, _ uuid.UUID) error {
	for id, q := range r.s.quotes {
		if q.ConvertedInvoiceID != nil && *q.ConvertedInvoiceID == invoice {
			q.ConvertedInvoiceID = nil
			r.s.quotes[id] = q
		}
	}
	return nil
}

type memQuoteItems struct{ s *memoryStore }

func (r memQuoteItems) Create(_ context.Context, item *domain.QuoteItem) error {
	r.s.quoteItems[item.ID] = *item
	return nil
}
func (r memQuoteItems) ListByQuote(_ context.Context, id, tenant uuid.UUID) ([]*domain.QuoteItem, error) {
	return filter(r.s.quoteItems, func(i domain.QuoteItem) bool { return i.QuoteID == id && i.TenantID == tenant }), nil
}
func (r memQuoteItems) Delete(_ context.Context, id, _, _ uuid.UUID) error {
	delete(r.s.quoteItems, id)
	return nil
}
func (r memQuoteItems) DeleteAllByQuote(_ context.Context, id, _ uuid.UUID) error {
	maps.DeleteFunc(r.s.quoteItems, func(_ uuid.UUID, i domain.QuoteItem) bool { return i.QuoteID == id })
	return nil
}

type memDunning struct{ s *memoryStore }

func (r memDunning) Create(_ context.Context, e *domain.DunningEntry) error {
	r.s.dunning[e.ID] = *e
	return nil
}
func (r memDunning) GetForUpdate(_ context.Context, id, tenant uuid.UUID) (*domain.DunningEntry, error) {
	return find(r.s.dunning, id, func(e domain.DunningEntry) bool { return e.TenantID == tenant })
}
func (r memDunning) Update(_ context.Context, e *domain.DunningEntry) error {
	r.s.dunning[e.ID] = *e
	return nil
}
func (r memDunning) ListByInvoice(_ context.Context, id, tenant uuid.UUID) ([]*domain.DunningEntry, error) {
	return filter(r.s.dunning, func(e domain.DunningEntry) bool { return e.InvoiceID == id && e.TenantID == tenant }), nil
}
func (r memDunning) ListPending(_ context.Context, tenant uuid.UUID) ([]*domain.DunningEntry, error) {
	return filter(r.s.dunning, func(e domain.DunningEntry) bool {
		return e.TenantID == tenant && e.Status == domain.DunningStatusPending
	}), nil
}
func (r memDunning) ListOverdue(ctx context.Context, tenant uuid.UUID, today string) ([]*domain.Invoice, error) {
	rows, _, err := memInvoices(r).List(ctx, tenant, domain.InvoiceFilter{Status: "overdue", Today: today})
	return slices.DeleteFunc(rows, func(i *domain.Invoice) bool { return i.DueDate >= today }), err
}
func (r memDunning) GetConfig(_ context.Context, tenant uuid.UUID) (*domain.DunningConfig, error) {
	return find(r.s.configs, tenant, func(domain.DunningConfig) bool { return true })
}
func (r memDunning) UpsertConfig(_ context.Context, c *domain.DunningConfig) error {
	r.s.configs[c.TenantID] = *c
	return nil
}

type memBank struct{ s *memoryStore }

func (r memBank) Create(_ context.Context, tx *domain.BankTransaction) (bool, error) {
	if len(filter(r.s.bank, func(b domain.BankTransaction) bool {
		return b.TenantID == tx.TenantID && b.Fingerprint == tx.Fingerprint
	})) > 0 {
		return false, nil
	}
	r.s.bank[tx.ID] = *tx
	return true, nil
}
func (r memBank) GetForUpdate(_ context.Context, id, tenant uuid.UUID) (*domain.BankTransaction, error) {
	return find(r.s.bank, id, func(b domain.BankTransaction) bool { return b.TenantID == tenant })
}
func (r memBank) List(_ context.Context, tenant uuid.UUID, matched *bool, _ int) ([]*domain.BankTransaction, error) {
	return filter(r.s.bank, func(b domain.BankTransaction) bool {
		return b.TenantID == tenant && (matched == nil || *matched == (b.MatchConfidence == domain.MatchConfirmed))
	}), nil
}
func (r memBank) ListBetween(_ context.Context, tenant uuid.UUID, from, to string) ([]*domain.BankTransaction, error) {
	return filter(r.s.bank, func(b domain.BankTransaction) bool {
		return b.TenantID == tenant && b.BookingDate >= from && b.BookingDate <= to
	}), nil
}
func (r memBank) UpdateMatch(_ context.Context, id, _ uuid.UUID, invoice *uuid.UUID, confidence string) error {
	tx := r.s.bank[id]
	tx.MatchedInvoiceID, tx.MatchConfidence = invoice, confidence
	r.s.bank[id] = tx
	return nil
}

// fakeCompany liefert vollständige Firmendaten oder einen Fehler.
type fakeCompany struct {
	issuer domain.Issuer
	err    error
}

func (f *fakeCompany) Current(context.Context, string) (*domain.Issuer, error) {
	if f.err != nil {
		return nil, f.err
	}
	issuer := f.issuer
	return &issuer, nil
}

// fakeMailer merkt sich versendete Nachrichten.
type fakeMailer struct {
	sent []application.Mail
	err  error
}

func (f *fakeMailer) Send(_ context.Context, _ string, message application.Mail) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, message)
	return nil
}
