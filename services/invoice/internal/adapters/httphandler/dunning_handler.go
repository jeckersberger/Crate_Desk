package httphandler

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
)

// DunningHandler handles dunning (Mahnwesen) HTTP endpoints.
type DunningHandler struct {
	service *application.DunningService
	logger  zerolog.Logger
}

// NewDunningHandler creates a new DunningHandler.
func NewDunningHandler(service *application.DunningService, logger zerolog.Logger) *DunningHandler {
	return &DunningHandler{service: service, logger: logger.With().Str("handler", "dunning").Logger()}
}

// ListOverdue liefert überfällige Rechnungen mit fälliger Mahnstufe.
func (h *DunningHandler) ListOverdue(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.GetOverdueInvoices(c.Context(), c.tenantID)
	})
}

// ListPending liefert vorgemerkte Mahnungen.
func (h *DunningHandler) ListPending(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.ListPending(c.Context(), c.tenantID)
	})
}

// SendReminder erstellt eine Mahnung und stellt sie zu.
func (h *DunningHandler) SendReminder(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		var req application.CreateReminderRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.CreateReminder(c.Context(), c.tenantID, req, c.authorization())
	})
}

// ListEntries liefert die Mahnungen einer Rechnung.
func (h *DunningHandler) ListEntries(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.ListByInvoice(c.Context(), id, c.tenantID)
	})
}

// SendEntry versendet eine vorgemerkte Mahnung.
func (h *DunningHandler) SendEntry(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req struct {
			Delivery string `json:"delivery"`
		}
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.SendEntry(c.Context(), id, c.tenantID, req.Delivery, c.authorization())
	})
}

// CancelEntry verwirft eine vorgemerkte Mahnung.
func (h *DunningHandler) CancelEntry(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.CancelEntry(c.Context(), id, c.tenantID)
	})
}

// GeneratePDF liefert das Mahnschreiben.
func (h *DunningHandler) GeneratePDF(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		name, raw, err := h.service.LetterPDF(c.Context(), id, c.tenantID, c.authorization())
		if err != nil {
			return nil, err
		}
		return pdfFile{name, raw}, nil
	})
}

// GetConfig returns the dunning configuration for the current tenant.
func (h *DunningHandler) GetConfig(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.GetConfig(c.Context(), c.tenantID)
	})
}

// UpdateConfig updates the dunning configuration for the current tenant.
func (h *DunningHandler) UpdateConfig(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		var req application.UpdateDunningConfigRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.UpdateConfig(c.Context(), c.tenantID, req)
	})
}

// RunCheck startet den Mahnlauf.
func (h *DunningHandler) RunCheck(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.RunDunningCheck(c.Context(), c.tenantID, c.authorization())
	})
}
