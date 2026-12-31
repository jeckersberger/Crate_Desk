package httphandler

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
)

const incomingPath = "/api/v1/expenses/e-invoices"

// IncomingHandler bedient empfangene E-Rechnungen.
type IncomingHandler struct {
	service *application.IncomingService
	logger  zerolog.Logger
}

func NewIncomingHandler(service *application.IncomingService, logger zerolog.Logger) *IncomingHandler {
	return &IncomingHandler{service, logger.With().Str("handler", "incoming-invoice").Logger()}
}

func (h *IncomingHandler) List(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		params := pagination.Parse(r)
		items, total, err := h.service.List(c.Context(), c.tenantID, params.Page, params.PerPage)
		return listPage{items, response.Meta{Page: params.Page, PerPage: params.PerPage, Total: total}}, err
	})
}

// Upload nimmt XML oder PDF als multipart/form-data im Feld "file" an.
func (h *IncomingHandler) Upload(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		name, content, err := readFile(r)
		if err != nil {
			return nil, err
		}
		return h.service.Upload(c.Context(), c.tenantID, c.userID, name, content)
	})
}

func (h *IncomingHandler) Get(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("incomingId")
		if err != nil {
			return nil, err
		}
		return h.service.GetByID(c.Context(), id, c.tenantID)
	})
}

// Download liefert die Originaldatei unverändert und immer als Anhang.
func (h *IncomingHandler) Download(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("incomingId")
		if err != nil {
			return nil, err
		}
		invoice, err := h.service.Download(c.Context(), id, c.tenantID)
		if err != nil {
			return nil, err
		}
		return file{invoice.FileName, invoice.MimeType, invoice.Content}, nil
	})
}

func (h *IncomingHandler) Adopt(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		id, err := c.id("incomingId")
		if err != nil {
			return nil, err
		}
		var input application.AdoptInput
		if err := c.decode(&input); err != nil {
			return nil, err
		}
		return h.service.Adopt(c.Context(), id, c.tenantID, c.userID, input)
	})
}

func (h *IncomingHandler) Delete(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("incomingId")
		if err != nil {
			return nil, err
		}
		return empty{}, h.service.Delete(c.Context(), id, c.tenantID)
	})
}
