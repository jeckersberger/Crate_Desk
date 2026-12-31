package httphandler

import (
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// LayoutHandler bedient den Editor "Belege gestalten" und die Belege ohne Rechnungscharakter.
type LayoutHandler struct {
	layouts   *application.LayoutService
	documents *application.DocumentService
	logger    zerolog.Logger
}

// NewLayoutHandler erzeugt den Handler.
func NewLayoutHandler(layouts *application.LayoutService, documents *application.DocumentService, logger zerolog.Logger) *LayoutHandler {
	return &LayoutHandler{layouts: layouts, documents: documents, logger: logger.With().Str("handler", "layout").Logger()}
}

// Register ergänzt die Endpunkte unter /api/v1/invoices, die nur Administratoren und Manager nutzen.
func (h *LayoutHandler) Register(r chi.Router) {
	r.Get("/layouts", h.Get)
	r.Put("/layouts", h.Save)
	r.Post("/layouts/preview", h.Preview)
}

// RegisterDocuments ergänzt die Belege zum Auftrag. Liefer- und Rückgabescheine enthalten
// keine Preise, deshalb darf auch das Lager damit arbeiten; mayUse prüft die Belegart.
func (h *LayoutHandler) RegisterDocuments(r chi.Router) {
	r.Get("/", h.ListDocuments)
	r.Get("/{id}/pdf", h.DocumentPDF)
	r.With(middleware.RequireRole("admin", "manager", "user")).Post("/", h.CreateDocument)
	r.With(middleware.RequireRole("admin", "manager")).Post("/{id}/send", h.SendDocument)
}

func (c call) mayUse(kind string) bool {
	role := middleware.GetClaims(c.Context()).Role
	return role == "admin" || role == "manager" || kind == domain.LayoutDeliveryNote || kind == domain.LayoutReturnNote
}

func (c call) userID() uuid.UUID { return middleware.GetClaims(c.Context()).UserID }

// Get liefert Vorlagen, Standardvorlagen und erlaubte Werte.
func (h *LayoutHandler) Get(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) { return h.layouts.Get(c.Context(), c.tenantID) })
}

// Save speichert alle Vorlagen; 409, wenn inzwischen jemand anderes gespeichert hat.
func (h *LayoutHandler) Save(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		var req application.SaveLayoutRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.layouts.Save(c.Context(), c.tenantID, c.userID(), req)
	})
}

// Preview liefert ein PDF mit Beispieldaten; gespeichert wird nichts.
func (h *LayoutHandler) Preview(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		var req application.PreviewRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		raw, err := h.layouts.Preview(c.Context(), c.tenantID, req, c.authorization())
		return pdfFile{"Vorschau", raw}, err
	})
}

// CreateDocument erstellt Auftragsbestätigung, Lieferschein oder Rückgabeschein.
func (h *LayoutHandler) CreateDocument(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		var req application.CreateDocumentRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		if !c.mayUse(req.Kind) {
			return nil, apperrors.ErrForbidden
		}
		return h.documents.Create(c.Context(), c.tenantID, c.userID(), req, c.authorization())
	})
}

// ListDocuments liefert die Belege eines Angebots (quote_id) oder Projekts (project_id).
func (h *LayoutHandler) ListDocuments(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		quoteID, err := c.optionalUUID("quote_id")
		if err != nil {
			return nil, err
		}
		projectID, err := c.optionalUUID("project_id")
		if err != nil {
			return nil, err
		}
		documents, err := h.documents.List(c.Context(), c.tenantID, domain.DocumentFilter{QuoteID: quoteID, ProjectID: projectID})
		return slices.DeleteFunc(documents, func(document *domain.BusinessDocument) bool { return !c.mayUse(document.Kind) }), err
	})
}

// SendDocument schickt dem Kunden die Auftragsbestätigung per E-Mail.
func (h *LayoutHandler) SendDocument(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.documents.SendEmail(c.Context(), id, c.tenantID, c.userID(), c.authorization())
	})
}

// DocumentPDF liefert das aufbewahrte PDF.
func (h *LayoutHandler) DocumentPDF(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		document, err := h.documents.PDF(c.Context(), id, c.tenantID)
		if err != nil {
			return nil, err
		}
		if !c.mayUse(document.Kind) {
			return nil, apperrors.ErrForbidden
		}
		return pdfFile{document.Number, document.PDF}, nil
	})
}
