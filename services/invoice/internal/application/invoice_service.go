package application

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// CreateInvoiceRequest legt einen Rechnungsentwurf an.
type CreateInvoiceRequest struct {
	CustomerName     string        `json:"customer_name"`
	CustomerEmail    string        `json:"customer_email"`
	CustomerAddress  string        `json:"customer_address"`
	CustomerVatID    string        `json:"customer_vat_id"`
	CustomerID       *uuid.UUID    `json:"customer_id"`
	ProjectID        *uuid.UUID    `json:"project_id"`
	InvoiceDate      string        `json:"invoice_date"`
	DueDate          string        `json:"due_date"`
	PerformanceDate  string        `json:"performance_date"`
	InvoiceType      string        `json:"invoice_type"`
	VatRate          *int64        `json:"vat_rate"`
	Kleinunternehmer bool          `json:"kleinunternehmer"`
	IsReverseCharge  bool          `json:"is_reverse_charge"`
	DiscountPct      int64         `json:"discount_pct"`
	Notes            string        `json:"notes"`
	Items            []ItemRequest `json:"items,omitempty"`
	domain.CashDiscount
	domain.EInvoiceData
}

// UpdateInvoiceRequest ändert einen Entwurf; nicht gesendete Felder bleiben.
// Wird Items gesendet, ersetzt die Liste alle Positionen.
type UpdateInvoiceRequest struct {
	CustomerName     *string        `json:"customer_name"`
	CustomerEmail    *string        `json:"customer_email"`
	CustomerAddress  *string        `json:"customer_address"`
	CustomerVatID    *string        `json:"customer_vat_id"`
	CustomerID       *uuid.UUID     `json:"customer_id"`
	ProjectID        *uuid.UUID     `json:"project_id"`
	InvoiceDate      *string        `json:"invoice_date"`
	DueDate          *string        `json:"due_date"`
	PerformanceDate  *string        `json:"performance_date"`
	Notes            *string        `json:"notes"`
	VatRate          *int64         `json:"vat_rate"`
	Kleinunternehmer *bool          `json:"kleinunternehmer"`
	IsReverseCharge  *bool          `json:"is_reverse_charge"`
	DiscountPct      *int64         `json:"discount_pct"`
	Items            *[]ItemRequest `json:"items"`
	CashDiscountUpdate
	EInvoiceUpdate
}

// CashDiscountUpdate ändert vereinbartes Skonto; nicht gesendete Felder bleiben.
type CashDiscountUpdate struct {
	CashDiscountPct  *int64 `json:"cash_discount_pct"`
	CashDiscountDays *int   `json:"cash_discount_days"`
}

func (u CashDiscountUpdate) apply(terms *domain.CashDiscount) {
	pick(&terms.CashDiscountPct, u.CashDiscountPct)
	pick(&terms.CashDiscountDays, u.CashDiscountDays)
}

// InvoiceService enthält die Anwendungsfälle rund um Rechnungen.
type InvoiceService struct {
	store   domain.Store
	company CompanyProvider
	mailer  Mailer
	logger  zerolog.Logger
	design  *Designer
}

// NewInvoiceService erzeugt den Dienst.
func NewInvoiceService(store domain.Store, company CompanyProvider, mailer Mailer, logger zerolog.Logger) *InvoiceService {
	return &InvoiceService{store: store, company: company, mailer: mailer, logger: logger.With().Str("service", "invoice").Logger()}
}

func validateInvoice(inv *domain.Invoice) error {
	if err := normalizeEInvoice(inv); err != nil {
		return err
	}
	if err := validateCustomer(inv.CustomerName, inv.CustomerEmail, inv.CustomerAddress); err != nil {
		return err
	}
	if err := validateLength("Die USt-IdNr. des Kunden", inv.CustomerVatID, 20); err != nil {
		return err
	}
	if err := validateLength("Die Notiz", inv.Notes, maxTextLength); err != nil {
		return err
	}
	if err := validateDate("Das Rechnungsdatum", inv.InvoiceDate, true); err != nil {
		return err
	}
	if err := validateDate("Das Fälligkeitsdatum", inv.DueDate, false); err != nil {
		return err
	}
	if err := validateDate("Das Leistungsdatum", inv.PerformanceDate, false); err != nil {
		return err
	}
	if inv.DueDate != "" && inv.DueDate < inv.InvoiceDate {
		return badRequest("Das Fälligkeitsdatum darf nicht vor dem Rechnungsdatum liegen.")
	}
	if inv.Kleinunternehmer && inv.IsReverseCharge {
		return badRequest("Kleinunternehmerregelung und Reverse Charge schließen sich aus.")
	}
	if err := validateDiscount(inv.DiscountPct); err != nil {
		return err
	}
	if err := validateCashDiscount(inv.CashDiscount); err != nil {
		return err
	}
	if inv.Offered() && !slices.Contains(domain.PayableTypes, inv.InvoiceType) {
		return badRequest("Skonto gibt es nur auf Rechnungen, die zu zahlen sind.")
	}
	if inv.Offered() && inv.DueDate != "" && inv.CashDiscountUntil() > inv.DueDate {
		return badRequest("Die Skontofrist darf nicht länger sein als das Zahlungsziel.")
	}
	return validateVatRate(inv.VatRate)
}

// Create legt einen Entwurf ohne Rechnungsnummer an. Die Nummer entsteht erst
// beim Abschluss, damit gelöschte Entwürfe keine Lücke hinterlassen.
func (s *InvoiceService) Create(ctx context.Context, tenantID uuid.UUID, req CreateInvoiceRequest) (*domain.Invoice, error) {
	invoiceType := req.InvoiceType
	switch invoiceType {
	case "":
		invoiceType = domain.InvoiceTypeInvoice
	case domain.InvoiceTypeInvoice, domain.InvoiceTypeAdvance, domain.InvoiceTypeProforma:
	case domain.InvoiceTypeCreditNote:
		return nil, badRequest("%s", creditNeedsInvoice)
	default:
		return nil, badRequest("Dieser Rechnungstyp kann nicht direkt angelegt werden.")
	}
	inv := &domain.Invoice{
		ID: uuid.New(), TenantID: tenantID, InvoiceType: invoiceType, Status: domain.StatusDraft,
		CustomerName: req.CustomerName, CustomerEmail: req.CustomerEmail, CustomerAddress: req.CustomerAddress,
		CustomerVatID: req.CustomerVatID, CustomerID: req.CustomerID, ProjectID: req.ProjectID,
		InvoiceDate: req.InvoiceDate, DueDate: req.DueDate, PerformanceDate: req.PerformanceDate,
		VatRate: 1900, Kleinunternehmer: req.Kleinunternehmer, IsReverseCharge: req.IsReverseCharge,
		DiscountPct: req.DiscountPct, Notes: req.Notes, CashDiscount: req.CashDiscount, EInvoiceData: req.EInvoiceData,
	}
	pick(&inv.VatRate, req.VatRate)
	if inv.Kleinunternehmer {
		inv.VatRate = 0
	}
	if inv.InvoiceDate == "" {
		inv.InvoiceDate = Today()
	}
	if inv.DueDate == "" {
		inv.DueDate = addDays(inv.InvoiceDate, 30)
	}
	if err := validateInvoice(inv); err != nil {
		return nil, err
	}
	items, err := buildInvoiceItems(inv, req.Items)
	if err != nil {
		return nil, err
	}
	if err := s.store.InTx(ctx, func(repos domain.Repositories) error { return insertDraft(ctx, repos, inv, items) }); err != nil {
		return nil, err
	}
	s.logger.Info().Str("invoice_id", inv.ID.String()).Msg("invoice draft created")
	return inv, nil
}

func buildInvoiceItems(inv *domain.Invoice, requests []ItemRequest) ([]*domain.InvoiceItem, error) {
	if len(requests) > maxItems {
		return nil, badRequest("Eine Rechnung darf höchstens %d Positionen haben.", maxItems)
	}
	items := make([]*domain.InvoiceItem, 0, len(requests))
	for i, request := range requests {
		rate, err := request.normalize(i+1, inv.VatRate, inv.Kleinunternehmer || inv.IsReverseCharge)
		if err != nil {
			return nil, err
		}
		items = append(items, &domain.InvoiceItem{
			Usage: request.Usage, ID: uuid.New(), TenantID: inv.TenantID, InvoiceID: inv.ID, Description: request.Description,
			Quantity: request.Quantity, Unit: request.Unit, UnitPrice: request.UnitPrice, VatRate: rate,
			DiscountPct: request.DiscountPct, Position: i + 1, EquipmentID: request.EquipmentID,
		})
	}
	return items, applyInvoiceTotals(inv, items)
}

func applyInvoiceTotals(inv *domain.Invoice, items []*domain.InvoiceItem) error {
	if err := checkDeductions(inv); err != nil {
		return err
	}
	totals := domain.InvoiceTotals(inv, items)
	inv.TotalNet, inv.TotalVat, inv.TotalGross = totals.Net, totals.Vat, totals.Gross
	return validateTotals(totals)
}

func insertDraft(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, items []*domain.InvoiceItem) error {
	if err := repos.Invoices.Create(ctx, inv); err != nil {
		return err
	}
	for _, item := range items {
		if err := repos.Items.Create(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

func (s *InvoiceService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Invoice, error) {
	return s.store.Repos().Invoices.GetByID(ctx, id, tenantID)
}

func (s *InvoiceService) List(ctx context.Context, tenantID uuid.UUID, filter domain.InvoiceFilter) ([]*domain.Invoice, int64, error) {
	if err := validateDate("Von", filter.From, false); err != nil {
		return nil, 0, err
	}
	if err := validateDate("Bis", filter.To, false); err != nil {
		return nil, 0, err
	}
	filter.Today = Today()
	return s.store.Repos().Invoices.List(ctx, tenantID, filter)
}

// Stats wertet Umsatz, Zahlungen und offene Forderungen aus.
func (s *InvoiceService) Stats(ctx context.Context, tenantID uuid.UUID, filter domain.StatsFilter) (*domain.InvoiceStats, error) {
	filter.Today = Today()
	if err := validatePeriod(filter.From, filter.To); err != nil {
		return nil, err
	}
	return s.store.Repos().Invoices.Stats(ctx, tenantID, filter)
}

// PaymentsByPeriod liefert die Zahlungen eines Zeitraums nach Zahltag.
func (s *InvoiceService) PaymentsByPeriod(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.PaymentEntry, error) {
	if err := validatePeriod(from, to); err != nil {
		return nil, err
	}
	return s.store.Repos().Payments.ListByPeriod(ctx, tenantID, from, to)
}

func validatePeriod(from, to string) error {
	if err := validateDate("Von", from, true); err != nil {
		return err
	}
	if err := validateDate("Bis", to, true); err != nil {
		return err
	}
	if from > to || daysBetween(from, to) > 3700 {
		return badRequest("Der Zeitraum ist ungültig (höchstens 10 Jahre).")
	}
	return nil
}

// lockDraft sperrt eine Rechnung und stellt sicher, dass sie noch Entwurf ist.
func lockDraft(ctx context.Context, repos domain.Repositories, id, tenantID uuid.UUID) (*domain.Invoice, error) {
	inv, err := repos.Invoices.GetByIDForUpdate(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if inv.Status != domain.StatusDraft {
		return nil, badRequest("Die Rechnung ist abgeschlossen und kann nicht mehr geändert werden.")
	}
	if inv.InvoiceType == domain.InvoiceTypeFinal {
		// Seit dem Anlegen kann ein Abschlag storniert, gutgeschrieben oder dazugekommen sein.
		inv.Deductions, err = collectDeductions(ctx, repos, inv)
	}
	return inv, err
}

// Update ändert Kopf und auf Wunsch alle Positionen eines Entwurfs gemeinsam.
func (s *InvoiceService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateInvoiceRequest) (*domain.Invoice, error) {
	var inv *domain.Invoice
	err := s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if inv, err = lockDraft(ctx, repos, id, tenantID); err != nil {
			return err
		}
		if inv.InvoiceType == domain.InvoiceTypeReversal {
			return conflict("Stornorechnungen können nicht bearbeitet werden.")
		}
		pick(&inv.CustomerName, req.CustomerName)
		pick(&inv.CustomerEmail, req.CustomerEmail)
		req.EInvoiceUpdate.apply(inv, req.CustomerAddress)
		pick(&inv.CustomerVatID, req.CustomerVatID)
		pick(&inv.InvoiceDate, req.InvoiceDate)
		pick(&inv.DueDate, req.DueDate)
		pick(&inv.PerformanceDate, req.PerformanceDate)
		pick(&inv.Notes, req.Notes)
		pick(&inv.VatRate, req.VatRate)
		pick(&inv.Kleinunternehmer, req.Kleinunternehmer)
		pick(&inv.IsReverseCharge, req.IsReverseCharge)
		pick(&inv.DiscountPct, req.DiscountPct)
		req.CashDiscountUpdate.apply(&inv.CashDiscount)
		if req.CustomerID != nil {
			inv.CustomerID = optionalID(*req.CustomerID)
		}
		if req.ProjectID != nil {
			inv.ProjectID = optionalID(*req.ProjectID)
		}
		if inv.Kleinunternehmer {
			inv.VatRate = 0
		}
		if err := validateInvoice(inv); err != nil {
			return err
		}
		if req.Items != nil {
			items, err := buildInvoiceItems(inv, *req.Items)
			if err != nil {
				return err
			}
			if err := settleTotals(ctx, repos, inv, items); err != nil {
				return err
			}
			if err := repos.Items.DeleteAllByInvoice(ctx, id, tenantID); err != nil {
				return err
			}
			for _, item := range items {
				if err := repos.Items.Create(ctx, item); err != nil {
					return err
				}
			}
			return repos.Invoices.Update(ctx, inv)
		}
		return recalculateInvoice(ctx, repos, inv)
	})
	return inv, err
}

// optionalID deutet die Null-UUID als "Bezug entfernen".
func optionalID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func recalculateInvoice(ctx context.Context, repos domain.Repositories, inv *domain.Invoice) error {
	items, err := repos.Items.ListByInvoice(ctx, inv.ID, inv.TenantID)
	if err != nil {
		return err
	}
	if err := settleTotals(ctx, repos, inv, items); err != nil {
		return err
	}
	return repos.Invoices.Update(ctx, inv)
}

// Delete entfernt einen Entwurf. Alte Entwürfe mit vergebener Nummer bleiben,
// weil sonst eine Lücke im Nummernkreis entstünde.
func (s *InvoiceService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	return s.store.InTx(ctx, func(repos domain.Repositories) error {
		inv, err := repos.Invoices.GetByIDForUpdate(ctx, id, tenantID)
		if err != nil {
			return err
		}
		if inv.Status != domain.StatusDraft {
			return conflict("Abgeschlossene Rechnungen können nur storniert werden.")
		}
		if inv.InvoiceNumber != "" {
			return conflict("Der Entwurf trägt bereits die Nummer %s. Bitte abschließen und stornieren, damit keine Lücke entsteht.", inv.InvoiceNumber)
		}
		if err := repos.Quotes.ClearConversion(ctx, id, tenantID); err != nil {
			return err
		}
		return repos.Invoices.Delete(ctx, id, tenantID)
	})
}

// AddItem ergänzt eine Position und rechnet die Summen neu.
func (s *InvoiceService) AddItem(ctx context.Context, invoiceID, tenantID uuid.UUID, req ItemRequest) (*domain.InvoiceItem, error) {
	var item *domain.InvoiceItem
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		inv, err := lockDraft(ctx, repos, invoiceID, tenantID)
		if err != nil {
			return err
		}
		existing, err := repos.Items.ListByInvoice(ctx, invoiceID, tenantID)
		if err != nil {
			return err
		}
		if len(existing) >= maxItems {
			return badRequest("Eine Rechnung darf höchstens %d Positionen haben.", maxItems)
		}
		rate, err := req.normalize(len(existing)+1, inv.VatRate, inv.Kleinunternehmer || inv.IsReverseCharge)
		if err != nil {
			return err
		}
		if req.Position == 0 {
			req.Position = len(existing) + 1
		}
		item = &domain.InvoiceItem{Usage: req.Usage, ID: uuid.New(), TenantID: tenantID, InvoiceID: invoiceID, Description: req.Description,
			Quantity: req.Quantity, Unit: req.Unit, UnitPrice: req.UnitPrice, VatRate: rate, DiscountPct: req.DiscountPct, Position: req.Position, EquipmentID: req.EquipmentID}
		if err := repos.Items.Create(ctx, item); err != nil {
			return err
		}
		return recalculateInvoice(ctx, repos, inv)
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// ListItems liefert die Positionen einer vorhandenen Rechnung der Firma.
func (s *InvoiceService) ListItems(ctx context.Context, invoiceID, tenantID uuid.UUID) ([]*domain.InvoiceItem, error) {
	repos := s.store.Repos()
	if _, err := repos.Invoices.GetByID(ctx, invoiceID, tenantID); err != nil {
		return nil, err
	}
	return repos.Items.ListByInvoice(ctx, invoiceID, tenantID)
}

// RemoveItem entfernt eine Position aus einem Entwurf.
func (s *InvoiceService) RemoveItem(ctx context.Context, invoiceID, itemID, tenantID uuid.UUID) error {
	return s.store.InTx(ctx, func(repos domain.Repositories) error {
		inv, err := lockDraft(ctx, repos, invoiceID, tenantID)
		if err != nil {
			return err
		}
		if err := repos.Items.Delete(ctx, itemID, invoiceID, tenantID); err != nil {
			return err
		}
		return recalculateInvoice(ctx, repos, inv)
	})
}
