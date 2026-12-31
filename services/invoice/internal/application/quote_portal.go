package application

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// tokenPattern entspricht 32 zufälligen Bytes in Base64-URL-Schreibweise.
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func newPublicToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate public token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// ShareResult enthält den Pfad der öffentlichen Angebotsansicht.
type ShareResult struct {
	Token      string `json:"token"`
	Path       string `json:"path"`
	ValidUntil string `json:"valid_until"`
	Status     string `json:"status"`
}

func shareResult(q *domain.Quote) *ShareResult {
	return &ShareResult{Token: q.PublicToken, Path: "/portal/quote/" + q.PublicToken, ValidUntil: q.ValidUntil, Status: q.Status}
}

// Share erzeugt den Kundenlink oder liefert den bestehenden. Ein Entwurf gilt
// damit als versendet und ist nicht mehr änderbar.
func (s *QuoteService) Share(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*ShareResult, error) {
	q, err := s.share(ctx, id, tenantID, authorization)
	if err != nil {
		return nil, err
	}
	return shareResult(q), nil
}

func (s *QuoteService) share(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*domain.Quote, error) {
	current, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, err
	}
	if issuer.Name == "" {
		return nil, badRequest("In den Firmendaten fehlt der Firmenname.")
	}
	var snapshot *domain.LayoutSnapshot
	if s.design != nil && current.Issuer == nil {
		if snapshot, err = s.design.resolve(ctx, quoteDesign(current, domain.LayoutQuote, issuer, authorization, true)); err != nil {
			return nil, err
		}
	}
	var q *domain.Quote
	err = s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if q, err = repos.Quotes.GetByIDForUpdate(ctx, id, tenantID); err != nil {
			return err
		}
		if q.Status != domain.QuoteStatusDraft && q.Status != domain.QuoteStatusSent {
			return conflict("Ein Kundenlink ist nur für Entwürfe und offene Angebote möglich.")
		}
		if err := checkSendable(ctx, repos, q); err != nil {
			return err
		}
		if q.PublicToken == "" || !tokenPattern.MatchString(q.PublicToken) {
			if q.PublicToken, err = newPublicToken(); err != nil {
				return err
			}
		}
		if q.Issuer == nil {
			q.Issuer = issuer
			if snapshot != nil {
				if err := repos.Layouts.Freeze(ctx, tenantID, id, freezeQuote, snapshot); err != nil {
					return err
				}
			}
		}
		q.Status = domain.QuoteStatusSent
		return repos.Quotes.Update(ctx, q)
	})
	if err != nil {
		return nil, err
	}
	return q, nil
}

// RevokeShare macht den Kundenlink ungültig.
func (s *QuoteService) RevokeShare(ctx context.Context, id, tenantID uuid.UUID) error {
	return s.store.InTx(ctx, func(repos domain.Repositories) error {
		q, err := repos.Quotes.GetByIDForUpdate(ctx, id, tenantID)
		if err != nil {
			return err
		}
		q.PublicToken = ""
		return repos.Quotes.Update(ctx, q)
	})
}

// SendEmail schickt dem Kunden das Angebot als PDF mit dem Link zur Annahme.
func (s *QuoteService) SendEmail(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*domain.Quote, error) {
	current, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if current.CustomerEmail == "" {
		return nil, badRequest("Beim Kunden ist keine E-Mail-Adresse hinterlegt.")
	}
	if s.publicURL == "" {
		return nil, conflict("Die öffentliche Adresse der Anwendung ist nicht eingerichtet (PUBLIC_APP_URL). Bitte den Kundenlink manuell weitergeben.")
	}
	q, err := s.share(ctx, id, tenantID, authorization)
	if err != nil {
		return nil, err
	}
	raw, err := s.renderQuote(ctx, q, authorization)
	if err != nil {
		return nil, err
	}
	html, err := RenderQuoteEmailHTML(q, q.Issuer.Name, s.publicURL+shareResult(q).Path)
	if err != nil {
		return nil, err
	}
	err = s.mailer.Send(ctx, authorization, Mail{
		To: q.CustomerEmail, Subject: fmt.Sprintf("%s %s - %s", inLanguage(q.Language).say("Angebot"), q.QuoteNumber, q.Issuer.Name), HTML: html,
		Attachments: []Attachment{{Filename: q.QuoteNumber + ".pdf", Data: raw}},
	})
	if err != nil {
		return nil, err
	}
	return q, nil
}

// RenderPDF erzeugt das Angebots-PDF.
func (s *QuoteService) RenderPDF(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*domain.Quote, []byte, error) {
	q, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, nil, err
	}
	raw, err := s.renderQuote(ctx, q, authorization)
	return q, raw, err
}

func (s *QuoteService) renderQuote(ctx context.Context, q *domain.Quote, authorization string) ([]byte, error) {
	items, err := s.store.Repos().QuoteItems.ListByQuote(ctx, q.ID, q.TenantID)
	if err != nil {
		return nil, err
	}
	issuer := q.Issuer
	if issuer == nil {
		if issuer, err = s.company.Current(ctx, authorization); err != nil {
			return nil, err
		}
	}
	data := QuotePDFData{Quote: q, Items: items, Company: *issuer}
	snapshot, err := s.store.Repos().Layouts.Frozen(ctx, q.TenantID, q.ID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil && q.Issuer == nil && s.design != nil {
		if snapshot, err = s.design.resolve(ctx, quoteDesign(q, domain.LayoutQuote, issuer, authorization, false)); err != nil {
			return nil, err
		}
	}
	if snapshot != nil {
		return renderSheet(quoteSheet(data), *issuer, snapshot)
	}
	var buffer bytes.Buffer
	if err := GenerateQuotePDF(&buffer, data); err != nil {
		return nil, fmt.Errorf("render quote pdf: %w", err)
	}
	return buffer.Bytes(), nil
}

// ---------------------------------------------------------------------------
// Öffentliche Angebotsansicht (ohne Anmeldung, nur mit Zufallsschlüssel)
// ---------------------------------------------------------------------------

// PublicQuote enthält ausschließlich Angaben, die der Kunde sehen darf.
type PublicQuote struct {
	QuoteNumber      string `json:"quote_number"`
	Status           string `json:"status"`
	CustomerName     string `json:"customer_name"`
	Subject          string `json:"subject"`
	IntroText        string `json:"intro_text"`
	OutroText        string `json:"outro_text"`
	QuoteDate        string `json:"quote_date"`
	ValidUntil       string `json:"valid_until"`
	Language         string `json:"language"`
	Kleinunternehmer bool   `json:"kleinunternehmer"`
	PaymentTermsDays int    `json:"payment_terms_days"`
	DiscountPct      int64  `json:"discount_pct"`
	domain.CashDiscount
	Deposit          int64             `json:"deposit"`
	TotalNet         int64             `json:"total_net"`
	TotalVat         int64             `json:"total_vat"`
	TotalGross       int64             `json:"total_gross"`
	VatGroups        []domain.VatGroup `json:"vat_groups"`
	CustomerResponse string            `json:"customer_response"`
	RespondedAt      *time.Time        `json:"responded_at"`
	CanRespond       bool              `json:"can_respond"`
}

// PublicQuoteItem ist eine Position ohne interne Kennungen.
type PublicQuoteItem struct {
	domain.Usage
	Position    int             `json:"position"`
	Description string          `json:"description"`
	Quantity    domain.Quantity `json:"quantity"`
	Unit        string          `json:"unit"`
	UnitPrice   int64           `json:"unit_price"`
	VatRate     int64           `json:"vat_rate"`
	DiscountPct int64           `json:"discount_pct"`
	TotalNet    int64           `json:"total_net"`
}

// PublicCompany sind die Kontaktdaten des Anbieters.
type PublicCompany struct {
	Name   string `json:"name"`
	Street string `json:"street"`
	Zip    string `json:"zip"`
	City   string `json:"city"`
	Phone  string `json:"phone"`
	Email  string `json:"email"`
}

// PublicView ist die Antwort der öffentlichen Angebotsansicht.
type PublicView struct {
	Quote   PublicQuote       `json:"quote"`
	Items   []PublicQuoteItem `json:"items"`
	Company PublicCompany     `json:"company"`
}

// loadPublic prüft die Form des Schlüssels, bevor die Datenbank gefragt wird.
func (s *QuoteService) loadPublic(ctx context.Context, token string) (*domain.Quote, error) {
	if !tokenPattern.MatchString(token) {
		return nil, apperrors.Wrap(apperrors.ErrNotFound, "Das Angebot wurde nicht gefunden oder der Link ist nicht mehr gültig.")
	}
	q, err := s.store.Repos().Quotes.GetByPublicToken(ctx, token)
	if err != nil || q.Status == domain.QuoteStatusDraft || q.Status == domain.QuoteStatusCancelled {
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		return nil, apperrors.Wrap(apperrors.ErrNotFound, "Das Angebot wurde nicht gefunden oder der Link ist nicht mehr gültig.")
	}
	if q.Status == domain.QuoteStatusSent && q.ValidUntil != "" && q.ValidUntil < Today() {
		q.Status = domain.QuoteStatusExpired
	}
	return q, nil
}

// GetPublic liefert die öffentliche Ansicht eines Angebots.
func (s *QuoteService) GetPublic(ctx context.Context, token string) (*PublicView, error) {
	q, err := s.loadPublic(ctx, token)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Repos().QuoteItems.ListByQuote(ctx, q.ID, q.TenantID)
	if err != nil {
		return nil, err
	}
	w := inLanguage(q.Language)
	view := &PublicView{Items: make([]PublicQuoteItem, len(items)), Quote: PublicQuote{
		QuoteNumber: q.QuoteNumber, Status: q.Status, CustomerName: q.CustomerName, Subject: q.Subject, IntroText: w.known(q.IntroText), OutroText: w.known(q.OutroText), Language: q.Language,
		QuoteDate: q.QuoteDate, ValidUntil: q.ValidUntil, Kleinunternehmer: q.Kleinunternehmer, PaymentTermsDays: q.PaymentTermsDays,
		DiscountPct: q.DiscountPct, CashDiscount: q.CashDiscount, Deposit: q.Deposit, TotalNet: q.TotalNet, TotalVat: q.TotalVat, TotalGross: q.TotalGross,
		VatGroups: domain.QuoteTotals(q, items).Groups, CustomerResponse: q.CustomerResponse, RespondedAt: q.CustomerResponseAt,
		CanRespond: q.Status == domain.QuoteStatusSent && q.CustomerResponse == "",
	}}
	for i, item := range items {
		line := domain.Line{Quantity: item.Quantity, UnitPrice: item.UnitPrice, DiscountPct: item.DiscountPct}
		usage := item.Usage
		usage.DurationUnit = w.duration(usage)
		view.Items[i] = PublicQuoteItem{Usage: usage, Position: i + 1, Description: item.Description, Quantity: item.Quantity, Unit: w.known(item.Unit),
			UnitPrice: item.UnitPrice, VatRate: item.VatRate, DiscountPct: item.DiscountPct, TotalNet: line.LineNet()}
	}
	if q.Issuer != nil {
		view.Company = PublicCompany{Name: q.Issuer.Name, Street: q.Issuer.Street, Zip: q.Issuer.Zip, City: q.Issuer.City, Phone: q.Issuer.Phone, Email: q.Issuer.Email}
	}
	return view, nil
}

// PublicPDF liefert das Angebots-PDF über den Kundenlink.
func (s *QuoteService) PublicPDF(ctx context.Context, token string) (string, []byte, error) {
	q, err := s.loadPublic(ctx, token)
	if err != nil {
		return "", nil, err
	}
	if q.Issuer == nil {
		return "", nil, conflict("Für dieses Angebot ist kein PDF verfügbar.")
	}
	raw, err := s.renderQuote(ctx, q, "")
	return q.QuoteNumber, raw, err
}

// RespondViaPortal speichert Annahme oder Ablehnung genau einmal. Die Prüfung
// von Status, Gültigkeit und früherer Antwort liegt in derselben Datenbankanweisung.
func (s *QuoteService) RespondViaPortal(ctx context.Context, token, response, message string) (*PublicView, error) {
	if response != domain.QuoteStatusAccepted && response != domain.QuoteStatusDeclined {
		return nil, badRequest("Die Antwort muss Annahme oder Ablehnung sein.")
	}
	message = strings.TrimSpace(message)
	if err := validateLength("Die Nachricht", message, 2000); err != nil {
		return nil, err
	}
	if _, err := s.loadPublic(ctx, token); err != nil {
		return nil, err
	}
	saved, err := s.store.Repos().Quotes.Respond(ctx, token, response, message, Today())
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, conflict("Das Angebot wurde bereits beantwortet oder ist abgelaufen.")
	}
	if s.onAnswer != nil {
		s.onAnswer()
	}
	return s.GetPublic(ctx, token)
}

// OnAnswer meldet sich nach jeder Kundenantwort, damit der Hinweis an die Firma gleich
// losgeht. Die Antwort ist dann schon gespeichert und hängt nicht mehr davon ab.
func (s *QuoteService) OnAnswer(wake func()) { s.onAnswer = wake }
