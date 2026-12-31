package httphandler

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// QuoteHandler handles quote HTTP endpoints.
type QuoteHandler struct {
	service *application.QuoteService
	logger  zerolog.Logger
}

// NewQuoteHandler creates a new QuoteHandler.
func NewQuoteHandler(service *application.QuoteService, logger zerolog.Logger) *QuoteHandler {
	return &QuoteHandler{service: service, logger: logger.With().Str("handler", "quote").Logger()}
}

// List liefert Angebote, gefiltert nach status, project_id, customer_id und q.
func (h *QuoteHandler) List(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		params := pagination.Parse(c.Request)
		projectID, err := c.optionalUUID("project_id")
		if err != nil {
			return nil, err
		}
		customerID, err := c.optionalUUID("customer_id")
		if err != nil {
			return nil, err
		}
		items, total, err := h.service.List(c.Context(), c.tenantID, domain.QuoteFilter{
			Page: params.Page, PerPage: params.PerPage, Status: c.URL.Query().Get("status"), ProjectID: projectID, CustomerID: customerID, Query: c.URL.Query().Get("q"),
		})
		return page{items, params, total}, err
	})
}

// Get returns a single quote.
func (h *QuoteHandler) Get(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.GetByID(c.Context(), id, c.tenantID)
	})
}

// Create legt ein Angebot im Entwurf an.
func (h *QuoteHandler) Create(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		var req application.CreateQuoteRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		created, err := h.service.Create(c.Context(), c.tenantID, req)
		if err != nil {
			return nil, err
		}
		h.service.RecordAuthor(c.Context(), c.tenantID, created.ID, c.authorization())
		return created, nil
	})
}

// Update ändert einen Entwurf.
func (h *QuoteHandler) Update(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.UpdateQuoteRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.Update(c.Context(), id, c.tenantID, req)
	})
}

// Delete löscht einen Entwurf.
func (h *QuoteHandler) Delete(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return map[string]string{"message": "Angebotsentwurf gelöscht"}, h.service.Delete(c.Context(), id, c.tenantID)
	})
}

// ListItems returns all items of a quote.
func (h *QuoteHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.ListItems(c.Context(), id, c.tenantID)
	})
}

// AddItem ergänzt eine Position im Entwurf.
func (h *QuoteHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.ItemRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.AddItem(c.Context(), id, c.tenantID, req)
	})
}

// RemoveItem entfernt eine Position aus dem Entwurf.
func (h *QuoteHandler) RemoveItem(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		itemID, err := c.id("itemId")
		if err != nil {
			return nil, err
		}
		return empty{}, h.service.RemoveItem(c.Context(), id, itemID, c.tenantID)
	})
}

// UpdateStatus wechselt den Status nach den erlaubten Übergängen.
func (h *QuoteHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.UpdateQuoteStatusRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.UpdateStatus(c.Context(), id, c.tenantID, req.Status)
	})
}

// LinkProject ordnet einem angenommenen Angebot sein Projekt zu.
func (h *QuoteHandler) LinkProject(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req struct {
			ProjectID uuid.UUID `json:"project_id"`
		}
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.LinkProject(c.Context(), id, c.tenantID, req.ProjectID)
	})
}

// ConvertToInvoice erstellt den Rechnungsentwurf zu einem angenommenen Angebot.
func (h *QuoteHandler) ConvertToInvoice(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req struct {
			PerformanceDate string `json:"performance_date"`
		}
		if c.ContentLength != 0 {
			if err := c.decode(&req); err != nil {
				return nil, err
			}
		}
		created, err := h.service.ConvertToInvoice(c.Context(), id, c.tenantID, req.PerformanceDate)
		if err != nil {
			return nil, err
		}
		h.service.RecordAuthor(c.Context(), c.tenantID, created.ID, c.authorization())
		return created, nil
	})
}

// GeneratePDF liefert das Angebot als PDF.
func (h *QuoteHandler) GeneratePDF(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		q, raw, err := h.service.RenderPDF(c.Context(), id, c.tenantID, c.authorization())
		if err != nil {
			return nil, err
		}
		return pdfFile{q.QuoteNumber, raw}, nil
	})
}

// Share erzeugt den Kundenlink.
func (h *QuoteHandler) Share(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.Share(c.Context(), id, c.tenantID, c.authorization())
	})
}

// RevokeShare macht den Kundenlink ungültig.
func (h *QuoteHandler) RevokeShare(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return empty{}, h.service.RevokeShare(c.Context(), id, c.tenantID)
	})
}

// SendEmail schickt dem Kunden Angebot und Link.
func (h *QuoteHandler) SendEmail(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.SendEmail(c.Context(), id, c.tenantID, c.authorization())
	})
}
