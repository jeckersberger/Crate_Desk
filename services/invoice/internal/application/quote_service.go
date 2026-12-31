package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const (
	defaultIntro = "Gerne unterbreiten wir Ihnen folgendes Angebot:"
	defaultOutro = "Wir freuen uns auf Ihre Rückmeldung."
)

// CreateQuoteRequest legt ein Angebot samt Positionen an.
type CreateQuoteRequest struct {
	CustomerName     string     `json:"customer_name"`
	CustomerEmail    string     `json:"customer_email"`
	CustomerAddress  string     `json:"customer_address"`
	CustomerID       *uuid.UUID `json:"customer_id"`
	ProjectID        *uuid.UUID `json:"project_id"`
	Subject          string     `json:"subject"`
	IntroText        string     `json:"intro_text"`
	OutroText        string     `json:"outro_text"`
	QuoteDate        string     `json:"quote_date"`
	ValidUntil       string     `json:"valid_until"`
	VatRate          *int64     `json:"vat_rate"`
	Kleinunternehmer bool       `json:"kleinunternehmer"`
	PaymentTermsDays *int       `json:"payment_terms_days"`
	DiscountPct      int64      `json:"discount_pct"`
	domain.CashDiscount
	Deposit  int64         `json:"deposit"`
	Notes    string        `json:"notes"`
	Language string        `json:"language"`
	Items    []ItemRequest `json:"items"`
	// ShopOrderID nennt die Bestellung im Webshop. Ein zweiter Aufruf liefert das
	// schon angelegte Angebot.
	ShopOrderID *uuid.UUID `json:"shop_order_id"`
}

// UpdateQuoteRequest ändert einen Entwurf; Items ersetzt alle Positionen.
type UpdateQuoteRequest struct {
	CustomerName     *string    `json:"customer_name"`
	CustomerEmail    *string    `json:"customer_email"`
	CustomerAddress  *string    `json:"customer_address"`
	CustomerID       *uuid.UUID `json:"customer_id"`
	ProjectID        *uuid.UUID `json:"project_id"`
	Subject          *string    `json:"subject"`
	IntroText        *string    `json:"intro_text"`
	OutroText        *string    `json:"outro_text"`
	QuoteDate        *string    `json:"quote_date"`
	ValidUntil       *string    `json:"valid_until"`
	VatRate          *int64     `json:"vat_rate"`
	Kleinunternehmer *bool      `json:"kleinunternehmer"`
	PaymentTermsDays *int       `json:"payment_terms_days"`
	DiscountPct      *int64     `json:"discount_pct"`
	CashDiscountUpdate
	Deposit  *int64         `json:"deposit"`
	Notes    *string        `json:"notes"`
	Language *string        `json:"language"`
	Items    *[]ItemRequest `json:"items"`
}

// UpdateQuoteStatusRequest fordert einen Statuswechsel an.
type UpdateQuoteStatusRequest struct {
	Status string `json:"status"`
}

// QuoteService enthält die Anwendungsfälle rund um Angebote.
type QuoteService struct {
	store     domain.Store
	company   CompanyProvider
	mailer    Mailer
	publicURL string
	logger    zerolog.Logger
	design    *Designer
	onAnswer  func()
}

// NewQuoteService erzeugt den Dienst. publicURL ist die Adresse der Oberfläche
// für Links in E-Mails an Kunden.
func NewQuoteService(store domain.Store, company CompanyProvider, mailer Mailer, publicURL string, logger zerolog.Logger) *QuoteService {
	return &QuoteService{store: store, company: company, mailer: mailer, publicURL: strings.TrimRight(publicURL, "/"), logger: logger.With().Str("service", "quote").Logger()}
}

func validateQuote(q *domain.Quote) error {
	if err := documentLanguage(&q.Language); err != nil {
		return err
	}
	if err := validateCustomer(q.CustomerName, q.CustomerEmail, q.CustomerAddress); err != nil {
		return err
	}
	for _, field := range []struct {
		label, value string
		limit        int
	}{{"Der Betreff", q.Subject, maxNameLength}, {"Der Einleitungstext", q.IntroText, maxTextLength}, {"Der Schlusstext", q.OutroText, maxTextLength}, {"Die Notiz", q.Notes, maxTextLength}} {
		if err := validateLength(field.label, field.value, field.limit); err != nil {
			return err
		}
	}
	if err := validateDate("Das Angebotsdatum", q.QuoteDate, true); err != nil {
		return err
	}
	if err := validateDate("Die Gültigkeit", q.ValidUntil, true); err != nil {
		return err
	}
	if q.ValidUntil < q.QuoteDate {
		return badRequest("Die Gültigkeit darf nicht vor dem Angebotsdatum enden.")
	}
	if q.PaymentTermsDays < 0 || q.PaymentTermsDays > 365 {
		return badRequest("Das Zahlungsziel muss zwischen 0 und 365 Tagen liegen.")
	}
	if err := validateDiscount(q.DiscountPct); err != nil {
		return err
	}
	if err := validateCashDiscount(q.CashDiscount); err != nil {
		return err
	}
	if q.CashDiscountDays > q.PaymentTermsDays {
		return badRequest("Die Skontofrist darf nicht länger sein als das Zahlungsziel.")
	}
	if q.Deposit < 0 || q.Deposit > maxUnitPrice {
		return badRequest("Die Kaution muss zwischen 0 und 10 Mio. Euro liegen.")
	}
	return validateVatRate(q.VatRate)
}

func buildQuoteItems(q *domain.Quote, requests []ItemRequest) ([]*domain.QuoteItem, error) {
	if len(requests) > maxItems {
		return nil, badRequest("Ein Angebot darf höchstens %d Positionen haben.", maxItems)
	}
	items := make([]*domain.QuoteItem, 0, len(requests))
	for i, request := range requests {
		rate, err := request.normalize(i+1, q.VatRate, q.Kleinunternehmer)
		if err != nil {
			return nil, err
		}
		items = append(items, &domain.QuoteItem{Usage: request.Usage, ID: uuid.New(), TenantID: q.TenantID, QuoteID: q.ID, Description: request.Description,
			Quantity: request.Quantity, Unit: request.Unit, UnitPrice: request.UnitPrice, VatRate: rate, DiscountPct: request.DiscountPct, Position: i + 1, EquipmentID: request.EquipmentID, Article: request.Article})
	}
	return items, applyQuoteTotals(q, items)
}

func applyQuoteTotals(q *domain.Quote, items []*domain.QuoteItem) error {
	totals := domain.QuoteTotals(q, items)
	q.TotalNet, q.TotalVat, q.TotalGross = totals.Net, totals.Vat, totals.Gross
	return validateTotals(totals)
}

// Create legt ein Angebot im Entwurf an.
func (s *QuoteService) Create(ctx context.Context, tenantID uuid.UUID, req CreateQuoteRequest) (*domain.Quote, error) {
	q := &domain.Quote{
		ID: uuid.New(), TenantID: tenantID, Status: domain.QuoteStatusDraft,
		CustomerName: req.CustomerName, CustomerEmail: req.CustomerEmail, CustomerAddress: req.CustomerAddress,
		CustomerID: req.CustomerID, ProjectID: req.ProjectID, Subject: req.Subject, IntroText: req.IntroText, OutroText: req.OutroText,
		QuoteDate: req.QuoteDate, ValidUntil: req.ValidUntil, VatRate: 1900, Kleinunternehmer: req.Kleinunternehmer,
		PaymentTermsDays: 14, DiscountPct: req.DiscountPct, CashDiscount: req.CashDiscount, Deposit: req.Deposit, Notes: req.Notes, Language: req.Language, ShopOrderID: req.ShopOrderID,
	}
	pick(&q.VatRate, req.VatRate)
	pick(&q.PaymentTermsDays, req.PaymentTermsDays)
	if q.Kleinunternehmer {
		q.VatRate = 0
	}
	if q.QuoteDate == "" {
		q.QuoteDate = Today()
	}
	if q.ValidUntil == "" {
		q.ValidUntil = addDays(q.QuoteDate, 30)
	}
	if q.IntroText == "" {
		q.IntroText = defaultIntro
	}
	if q.OutroText == "" {
		q.OutroText = defaultOutro
	}
	if err := validateQuote(q); err != nil {
		return nil, err
	}
	items, err := buildQuoteItems(q, req.Items)
	if err != nil {
		return nil, err
	}
	err = s.store.InTx(ctx, func(repos domain.Repositories) error {
		if req.ShopOrderID != nil {
			if existing, err := repos.Quotes.FindByShopOrder(ctx, tenantID, *req.ShopOrderID); err != nil || existing != nil {
				q = existing
				return err
			}
		}
		year := nowBerlin().Year()
		number, err := repos.Sequences.NextNumber(ctx, tenantID, "AN", year)
		if err != nil {
			return err
		}
		q.QuoteNumber = fmt.Sprintf("AN-%d-%05d", year, number)
		if err := repos.Quotes.Create(ctx, q); err != nil {
			return err
		}
		return createQuoteItems(ctx, repos, items)
	})
	if err != nil {
		return nil, err
	}
	return q, nil
}

func createQuoteItems(ctx context.Context, repos domain.Repositories, items []*domain.QuoteItem) error {
	for _, item := range items {
		if err := repos.QuoteItems.Create(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

// GetByID liefert ein Angebot; abgelaufene Angebote werden dabei gekennzeichnet.
func (s *QuoteService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Quote, error) {
	repos := s.store.Repos()
	if err := repos.Quotes.ExpireSent(ctx, tenantID, Today()); err != nil {
		return nil, err
	}
	return repos.Quotes.GetByID(ctx, id, tenantID)
}

// List liefert eine Seite der Angebote.
func (s *QuoteService) List(ctx context.Context, tenantID uuid.UUID, filter domain.QuoteFilter) ([]*domain.Quote, int64, error) {
	repos := s.store.Repos()
	if err := repos.Quotes.ExpireSent(ctx, tenantID, Today()); err != nil {
		return nil, 0, err
	}
	return repos.Quotes.List(ctx, tenantID, filter)
}

func lockDraftQuote(ctx context.Context, repos domain.Repositories, id, tenantID uuid.UUID) (*domain.Quote, error) {
	q, err := repos.Quotes.GetByIDForUpdate(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if q.Status != domain.QuoteStatusDraft {
		return nil, badRequest("Nur Angebote im Entwurf können geändert oder gelöscht werden.")
	}
	return q, nil
}

// Update ändert Kopf und auf Wunsch alle Positionen eines Entwurfs.
func (s *QuoteService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateQuoteRequest) (*domain.Quote, error) {
	var q *domain.Quote
	err := s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if q, err = lockDraftQuote(ctx, repos, id, tenantID); err != nil {
			return err
		}
		pick(&q.CustomerName, req.CustomerName)
		pick(&q.CustomerEmail, req.CustomerEmail)
		pick(&q.CustomerAddress, req.CustomerAddress)
		pick(&q.Subject, req.Subject)
		pick(&q.IntroText, req.IntroText)
		pick(&q.OutroText, req.OutroText)
		pick(&q.QuoteDate, req.QuoteDate)
		pick(&q.ValidUntil, req.ValidUntil)
		pick(&q.VatRate, req.VatRate)
		pick(&q.Kleinunternehmer, req.Kleinunternehmer)
		pick(&q.PaymentTermsDays, req.PaymentTermsDays)
		pick(&q.DiscountPct, req.DiscountPct)
		req.CashDiscountUpdate.apply(&q.CashDiscount)
		pick(&q.Deposit, req.Deposit)
		pick(&q.Notes, req.Notes)
		pick(&q.Language, req.Language)
		if req.ProjectID != nil {
			q.ProjectID = optionalID(*req.ProjectID)
		}
		if req.CustomerID != nil {
			q.CustomerID = optionalID(*req.CustomerID)
		}
		if q.Kleinunternehmer {
			q.VatRate = 0
		}
		if err := validateQuote(q); err != nil {
			return err
		}
		if req.Items == nil {
			return recalculateQuote(ctx, repos, q)
		}
		items, err := buildQuoteItems(q, *req.Items)
		if err != nil {
			return err
		}
		if err := repos.QuoteItems.DeleteAllByQuote(ctx, id, tenantID); err != nil {
			return err
		}
		if err := createQuoteItems(ctx, repos, items); err != nil {
			return err
		}
		return repos.Quotes.Update(ctx, q)
	})
	if err != nil {
		return nil, err
	}
	return q, nil
}

func recalculateQuote(ctx context.Context, repos domain.Repositories, q *domain.Quote) error {
	items, err := repos.QuoteItems.ListByQuote(ctx, q.ID, q.TenantID)
	if err != nil {
		return err
	}
	if err := applyQuoteTotals(q, items); err != nil {
		return err
	}
	return repos.Quotes.Update(ctx, q)
}

// Delete löscht einen Entwurf endgültig.
func (s *QuoteService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	return s.store.InTx(ctx, func(repos domain.Repositories) error {
		if _, err := lockDraftQuote(ctx, repos, id, tenantID); err != nil {
			return err
		}
		return repos.Quotes.Delete(ctx, id, tenantID)
	})
}

// AddItem ergänzt eine Position im Entwurf.
func (s *QuoteService) AddItem(ctx context.Context, quoteID, tenantID uuid.UUID, req ItemRequest) (*domain.QuoteItem, error) {
	var item *domain.QuoteItem
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		q, err := lockDraftQuote(ctx, repos, quoteID, tenantID)
		if err != nil {
			return err
		}
		existing, err := repos.QuoteItems.ListByQuote(ctx, quoteID, tenantID)
		if err != nil {
			return err
		}
		if len(existing) >= maxItems {
			return badRequest("Ein Angebot darf höchstens %d Positionen haben.", maxItems)
		}
		rate, err := req.normalize(len(existing)+1, q.VatRate, q.Kleinunternehmer)
		if err != nil {
			return err
		}
		if req.Position == 0 {
			req.Position = len(existing) + 1
		}
		item = &domain.QuoteItem{Usage: req.Usage, ID: uuid.New(), TenantID: tenantID, QuoteID: quoteID, Description: req.Description,
			Quantity: req.Quantity, Unit: req.Unit, UnitPrice: req.UnitPrice, VatRate: rate, DiscountPct: req.DiscountPct, Position: req.Position, EquipmentID: req.EquipmentID, Article: req.Article}
		if err := repos.QuoteItems.Create(ctx, item); err != nil {
			return err
		}
		return recalculateQuote(ctx, repos, q)
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// ListItems liefert die Positionen eines vorhandenen Angebots der Firma.
func (s *QuoteService) ListItems(ctx context.Context, quoteID, tenantID uuid.UUID) ([]*domain.QuoteItem, error) {
	repos := s.store.Repos()
	if _, err := repos.Quotes.GetByID(ctx, quoteID, tenantID); err != nil {
		return nil, err
	}
	return repos.QuoteItems.ListByQuote(ctx, quoteID, tenantID)
}

// RemoveItem entfernt eine Position aus einem Entwurf.
func (s *QuoteService) RemoveItem(ctx context.Context, quoteID, itemID, tenantID uuid.UUID) error {
	return s.store.InTx(ctx, func(repos domain.Repositories) error {
		q, err := lockDraftQuote(ctx, repos, quoteID, tenantID)
		if err != nil {
			return err
		}
		if err := repos.QuoteItems.Delete(ctx, itemID, quoteID, tenantID); err != nil {
			return err
		}
		return recalculateQuote(ctx, repos, q)
	})
}

// UpdateStatus wechselt den Status nach den erlaubten Übergängen. Zurück in den
// Entwurf verwirft Kundenlink und Kundenantwort.
func (s *QuoteService) UpdateStatus(ctx context.Context, id, tenantID uuid.UUID, status string) (*domain.Quote, error) {
	if !domain.IsQuoteStatus(status) {
		return nil, badRequest("Der Angebotsstatus ist unbekannt.")
	}
	var q *domain.Quote
	err := s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if q, err = repos.Quotes.GetByIDForUpdate(ctx, id, tenantID); err != nil {
			return err
		}
		if !q.CanTransition(status) {
			return conflict("Dieser Statuswechsel ist nicht möglich.")
		}
		if status == domain.QuoteStatusSent {
			if err := checkSendable(ctx, repos, q); err != nil {
				return err
			}
		}
		if status == domain.QuoteStatusDraft {
			q.PublicToken, q.CustomerResponse, q.CustomerResponseMessage, q.CustomerResponseAt, q.Issuer = "", "", "", nil, nil
			if err := repos.Layouts.Unfreeze(ctx, tenantID, id); err != nil {
				return err
			}
		}
		q.Status = status
		return repos.Quotes.Update(ctx, q)
	})
	if err != nil {
		return nil, err
	}
	return q, nil
}

// checkSendable verlangt Positionen und eine noch laufende Gültigkeit.
func checkSendable(ctx context.Context, repos domain.Repositories, q *domain.Quote) error {
	items, err := repos.QuoteItems.ListByQuote(ctx, q.ID, q.TenantID)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return badRequest("Das Angebot hat keine Positionen.")
	}
	if q.ValidUntil < Today() {
		return badRequest("Die Gültigkeit des Angebots ist abgelaufen.")
	}
	return nil
}

// LinkProject ordnet das Projekt zu, das aus einem angenommenen Angebot entstanden
// ist. Ein daraus schon erstellter Rechnungsentwurf ohne Projekt wird mitgezogen.
func (s *QuoteService) LinkProject(ctx context.Context, id, tenantID, projectID uuid.UUID) (*domain.Quote, error) {
	if projectID == uuid.Nil {
		return nil, badRequest("Das Projekt fehlt.")
	}
	var q *domain.Quote
	err := s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if q, err = repos.Quotes.GetByIDForUpdate(ctx, id, tenantID); err != nil {
			return err
		}
		if q.Status != domain.QuoteStatusAccepted {
			return conflict("Nur angenommene Angebote können einem Projekt zugeordnet werden.")
		}
		if q.ProjectID != nil && *q.ProjectID != projectID {
			return conflict("Dieses Angebot gehört bereits zu einem anderen Projekt.")
		}
		q.ProjectID = &projectID
		if err := repos.Quotes.Update(ctx, q); err != nil || q.ConvertedInvoiceID == nil {
			return err
		}
		inv, err := repos.Invoices.GetByIDForUpdate(ctx, *q.ConvertedInvoiceID, tenantID)
		if err != nil {
			return err
		}
		if inv.Status != domain.StatusDraft || inv.ProjectID != nil {
			return nil
		}
		inv.ProjectID = &projectID
		return repos.Invoices.Update(ctx, inv)
	})
	if err != nil {
		return nil, err
	}
	return q, nil
}

// ConvertToInvoice legt aus einem angenommenen Angebot genau einen Rechnungsentwurf an.
// Ohne Leistungsdatum gilt beim Abschluss das Rechnungsdatum.
func (s *QuoteService) ConvertToInvoice(ctx context.Context, quoteID, tenantID uuid.UUID, performanceDate string) (*domain.Invoice, error) {
	if err := validateDate("Das Leistungsdatum", performanceDate, false); err != nil {
		return nil, err
	}
	var inv *domain.Invoice
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		q, err := repos.Quotes.GetByIDForUpdate(ctx, quoteID, tenantID)
		if err != nil {
			return err
		}
		if q.ConvertedInvoiceID != nil {
			return conflict("Aus diesem Angebot wurde bereits eine Rechnung erstellt.")
		}
		if q.Status != domain.QuoteStatusAccepted {
			return conflict("Nur angenommene Angebote können in eine Rechnung umgewandelt werden.")
		}
		sources, err := repos.QuoteItems.ListByQuote(ctx, quoteID, tenantID)
		if err != nil {
			return err
		}
		today, w := Today(), inLanguage(q.Language)
		inv = &domain.Invoice{
			ID: uuid.New(), TenantID: tenantID, InvoiceType: domain.InvoiceTypeInvoice, Status: domain.StatusDraft,
			CustomerName: q.CustomerName, CustomerEmail: q.CustomerEmail, CustomerAddress: q.CustomerAddress, CustomerID: q.CustomerID,
			ProjectID: q.ProjectID, QuoteID: &quoteID, InvoiceDate: today, DueDate: addDays(today, q.PaymentTermsDays), PerformanceDate: performanceDate,
			VatRate: q.VatRate, Kleinunternehmer: q.Kleinunternehmer, DiscountPct: q.DiscountPct, CashDiscount: q.CashDiscount,
			Notes:        w.sayf("Gemäß Angebot %s vom %s", q.QuoteNumber, w.date(q.QuoteDate)),
			EInvoiceData: domain.EInvoiceData{Language: q.Language, EInvoiceFormat: einvoice.FormatZUGFeRD, PaymentMeansCode: einvoice.PaySepaTransfer},
		}
		inv.SplitAddress()
		items := make([]*domain.InvoiceItem, len(sources))
		for i, source := range sources {
			items[i] = &domain.InvoiceItem{Usage: source.Usage, ID: uuid.New(), TenantID: tenantID, InvoiceID: inv.ID, Description: source.Description,
				Quantity: source.Quantity, Unit: source.Unit, UnitPrice: source.UnitPrice, VatRate: source.VatRate,
				DiscountPct: source.DiscountPct, Position: source.Position, EquipmentID: source.EquipmentID}
		}
		if err := applyInvoiceTotals(inv, items); err != nil {
			return err
		}
		if err := insertDraft(ctx, repos, inv, items); err != nil {
			return err
		}
		q.ConvertedInvoiceID = &inv.ID
		return repos.Quotes.Update(ctx, q)
	})
	if err != nil {
		return nil, err
	}
	return inv, nil
}
