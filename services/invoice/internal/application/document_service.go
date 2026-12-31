package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// documentPrefixes sind eigene Nummernkreise neben denen für Rechnungen und Angebote.
var documentPrefixes = map[string]string{domain.LayoutOrderConfirmation: "AB", domain.LayoutDeliveryNote: "LS", domain.LayoutReturnNote: "RS"}

// CreateDocumentRequest erstellt einen Beleg aus Angebot, Projekt oder Packliste.
// RequestID macht eine wiederholte Anfrage ungefährlich.
type CreateDocumentRequest struct {
	Kind       string     `json:"kind"`
	QuoteID    *uuid.UUID `json:"quote_id"`
	ProjectID  *uuid.UUID `json:"project_id"`
	PacklistID *uuid.UUID `json:"packlist_id"`
	RequestID  uuid.UUID  `json:"request_id"`
	// Language gilt für Belege aus einem Projekt; leer nimmt die Sprache des Kunden. Eine Auftragsbestätigung folgt ihrem Angebot.
	Language string `json:"language"`
}

// DocumentService erstellt Auftragsbestätigungen, Lieferscheine und Rückgabescheine.
type DocumentService struct {
	store   domain.Store
	company CompanyProvider
	mailer  Mailer
	design  *Designer
	logger  zerolog.Logger
}

// NewDocumentService erzeugt den Dienst.
func NewDocumentService(store domain.Store, company CompanyProvider, mailer Mailer, design *Designer, logger zerolog.Logger) *DocumentService {
	return &DocumentService{store: store, company: company, mailer: mailer, design: design, logger: logger.With().Str("service", "document").Logger()}
}

// draftDocument ist ein vorbereiteter Beleg; build entsteht erst mit der vergebenen Nummer.
type draftDocument struct {
	record     *domain.BusinessDocument
	customerID *uuid.UUID
	language   string
	build      func(head documentHead) *sheet
}

// Create erstellt den Beleg, vergibt die Nummer und bewahrt das fertige PDF auf.
func (s *DocumentService) Create(ctx context.Context, tenantID, userID uuid.UUID, req CreateDocumentRequest, authorization string) (*domain.BusinessDocument, error) {
	prefix, ok := documentPrefixes[req.Kind]
	if !ok {
		return nil, badRequest("Die Belegart ist unbekannt.")
	}
	if req.Language != "" && !validLanguage(req.Language) {
		return nil, badRequest("%s", unknownLanguage)
	}
	if req.RequestID == uuid.Nil {
		return nil, badRequest("Die Anfrage ist unvollständig.")
	}
	if existing, err := s.store.Repos().Documents.ByRequest(ctx, tenantID, req.RequestID); err != nil || existing != nil {
		return existing, err
	}
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, err
	}
	if issuer.Name == "" || issuer.Street == "" || issuer.Zip == "" || issuer.City == "" {
		return nil, badRequest("In den Firmendaten fehlen Name oder Anschrift (Einstellungen, Firma).")
	}
	draft, err := s.prepare(ctx, tenantID, req, authorization)
	if err != nil {
		return nil, err
	}
	record := draft.record
	record.ID, record.TenantID, record.Kind, record.RequestID, record.CreatedBy, record.DocumentDate = uuid.New(), tenantID, req.Kind, req.RequestID, userID, Today()
	snapshot, err := s.design.resolve(ctx, designRequest{kind: req.Kind, quoteID: record.QuoteID, tenantID: tenantID, documentID: record.ID, customerID: draft.customerID, projectID: record.ProjectID, language: draft.language,
		authorization: authorization, fallback: issuerContact(issuer), final: true, current: true})
	if err != nil {
		return nil, err
	}
	year := nowBerlin().Year()
	err = s.store.InTx(ctx, func(repos domain.Repositories) error {
		number, err := repos.Sequences.NextNumber(ctx, tenantID, prefix, year)
		if err != nil {
			return err
		}
		record.Number = fmt.Sprintf("%s-%d-%05d", prefix, year, number)
		content := draft.build(documentHead{Number: record.Number, Date: record.DocumentDate, Created: time.Now()})
		if record.PDF, err = renderSheet(content, *issuer, snapshot); err != nil {
			return err
		}
		return repos.Documents.Create(ctx, record)
	})
	if isConflict(err) {
		// Dieselbe Anfrage kam gleichzeitig zweimal an; der erste Beleg zählt.
		if existing, readErr := s.store.Repos().Documents.ByRequest(ctx, tenantID, req.RequestID); readErr == nil && existing != nil {
			return existing, nil
		}
	}
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("document_id", record.ID.String()).Str("number", record.Number).Msg("business document created")
	return record, nil
}

func (s *DocumentService) prepare(ctx context.Context, tenantID uuid.UUID, req CreateDocumentRequest, authorization string) (*draftDocument, error) {
	if req.Kind == domain.LayoutOrderConfirmation {
		quote, err := s.confirmedQuote(ctx, tenantID, req)
		if err != nil {
			return nil, err
		}
		if quote != nil {
			if req.Language != "" {
				quote.Language = req.Language
			}
			return s.fromQuote(ctx, quote)
		}
	}
	if req.ProjectID == nil {
		return nil, badRequest("Bitte ein Projekt auswählen.")
	}
	return s.fromProject(ctx, req, authorization)
}

// confirmedQuote sucht das angenommene Angebot, das bestätigt werden soll. Ohne Angebot
// liefert es nil, dann entsteht die Bestätigung aus dem Material des Projekts.
func (s *DocumentService) confirmedQuote(ctx context.Context, tenantID uuid.UUID, req CreateDocumentRequest) (*domain.Quote, error) {
	quotes := s.store.Repos().Quotes
	if req.QuoteID != nil {
		quote, err := quotes.GetByID(ctx, *req.QuoteID, tenantID)
		if err != nil {
			return nil, err
		}
		if quote.Status != domain.QuoteStatusAccepted {
			return nil, conflict("Eine Auftragsbestätigung gibt es erst, wenn das Angebot angenommen ist.")
		}
		return quote, nil
	}
	if req.ProjectID == nil {
		return nil, badRequest("Bitte ein Angebot oder ein Projekt auswählen.")
	}
	accepted, _, err := quotes.List(ctx, tenantID, domain.QuoteFilter{Page: 1, PerPage: 2, Status: domain.QuoteStatusAccepted, ProjectID: req.ProjectID})
	if err != nil || len(accepted) == 0 {
		return nil, err
	}
	if len(accepted) > 1 {
		return nil, conflict("Zu diesem Projekt gibt es mehrere angenommene Angebote. Bitte die Auftragsbestätigung direkt beim gewünschten Angebot erstellen.")
	}
	return accepted[0], nil
}

func (s *DocumentService) fromQuote(ctx context.Context, quote *domain.Quote) (*draftDocument, error) {
	items, err := s.store.Repos().QuoteItems.ListByQuote(ctx, quote.ID, quote.TenantID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, badRequest("Das Angebot hat keine Positionen.")
	}
	return &draftDocument{record: &domain.BusinessDocument{CustomerName: quote.CustomerName, QuoteID: &quote.ID, ProjectID: quote.ProjectID}, customerID: quote.CustomerID, language: quote.Language,
		build: func(head documentHead) *sheet { return confirmationSheet(head, quote, items) }}, nil
}

func (s *DocumentService) fromProject(ctx context.Context, req CreateDocumentRequest, authorization string) (*draftDocument, error) {
	project, err := s.design.details.Project(ctx, authorization, *req.ProjectID)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, apperrors.Wrap(apperrors.ErrNotFound, "Das Projekt wurde nicht gefunden.")
	}
	if project.CustomerID == nil {
		return nil, badRequest("Dem Projekt ist noch kein Kunde zugeordnet.")
	}
	customer, err := s.design.details.Customer(ctx, authorization, *project.CustomerID)
	if err != nil {
		return nil, err
	}
	if customer == nil || strings.TrimSpace(customer.Name) == "" {
		return nil, badRequest("Der Kunde des Projekts wurde nicht gefunden.")
	}
	devices, err := s.design.details.Devices(ctx, authorization, *req.ProjectID, req.PacklistID)
	if err != nil {
		return nil, err
	}
	language := firstNonEmpty(req.Language, customer.Language)
	if !validLanguage(language) {
		language = germanCode
	}
	build := func(head documentHead) *sheet {
		head.Customer, head.Address, head.words = customer.Name, customer.BillingAddress, inLanguage(language)
		return deviceSheet(req.Kind, head, devices)
	}
	if len(build(documentHead{}).lines) == 0 {
		if req.Kind == domain.LayoutReturnNote {
			return nil, badRequest("Es wurde noch nichts ausgegeben. Einen Rückgabeschein gibt es erst nach der Ausgabe.")
		}
		return nil, badRequest("Für dieses Projekt ist noch kein Material fest eingeplant.")
	}
	return &draftDocument{record: &domain.BusinessDocument{CustomerName: customer.Name, ProjectID: req.ProjectID, PacklistID: req.PacklistID}, customerID: project.CustomerID, language: language, build: build}, nil
}

// List liefert die Belege eines Angebots oder Projekts, die neuesten zuerst.
func (s *DocumentService) List(ctx context.Context, tenantID uuid.UUID, filter domain.DocumentFilter) ([]*domain.BusinessDocument, error) {
	if filter.QuoteID == nil && filter.ProjectID == nil {
		return nil, badRequest("Bitte ein Angebot oder ein Projekt angeben.")
	}
	return s.store.Repos().Documents.List(ctx, tenantID, filter)
}

// PDF liefert das aufbewahrte Dokument.
func (s *DocumentService) PDF(ctx context.Context, id, tenantID uuid.UUID) (*domain.BusinessDocument, error) {
	return s.store.Repos().Documents.Get(ctx, id, tenantID)
}

// SendEmail schickt dem Kunden die Auftragsbestätigung an die Adresse aus dem Angebot.
func (s *DocumentService) SendEmail(ctx context.Context, id, tenantID, userID uuid.UUID, authorization string) (*domain.BusinessDocument, error) {
	document, err := s.store.Repos().Documents.Get(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if document.Kind != domain.LayoutOrderConfirmation || document.QuoteID == nil {
		return nil, badRequest("Per E-Mail gehen nur Auftragsbestätigungen zu einem Angebot. Bitte das PDF herunterladen.")
	}
	quote, err := s.store.Repos().Quotes.GetByID(ctx, *document.QuoteID, tenantID)
	if err != nil {
		return nil, err
	}
	if quote.CustomerEmail == "" {
		return nil, badRequest("Im Angebot ist keine E-Mail-Adresse des Kunden hinterlegt.")
	}
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, err
	}
	html, err := RenderConfirmationEmailHTML(document, quote, issuer.Name)
	if err != nil {
		return nil, err
	}
	if err = s.mailer.Send(ctx, authorization, Mail{
		To: quote.CustomerEmail, Subject: fmt.Sprintf("%s %s - %s", inLanguage(quote.Language).say("Auftragsbestätigung"), document.Number, issuer.Name), HTML: html,
		Attachments: []Attachment{{Filename: document.Number + ".pdf", Data: document.PDF}},
	}); err != nil {
		return nil, err
	}
	// Die E-Mail ist unterwegs. Ein Fehler beim Vermerk darf nicht zum zweiten Versand verleiten.
	if err = s.store.Repos().Documents.AddMail(ctx, document, quote.CustomerEmail, userID); err != nil {
		s.logger.Error().Err(err).Str("document_id", id.String()).Msg("sent document not recorded")
	}
	return document, nil
}

func isConflict(err error) bool {
	var appErr *apperrors.AppError
	return errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusConflict
}
