package httphandler

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
)

type CategoryHandler struct {
	service *application.CategoryService
	logger  zerolog.Logger
}

func NewCategoryHandler(service *application.CategoryService, logger zerolog.Logger) *CategoryHandler {
	return &CategoryHandler{service, logger.With().Str("handler", "expense-category").Logger()}
}

func (h *CategoryHandler) Create(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		var req application.CreateCategoryRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.Create(c.Context(), c.tenantID, req)
	})
}

// CreateDefaults legt fehlende Standardkategorien an.
func (h *CategoryHandler) CreateDefaults(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.CreateDefaults(c.Context(), c.tenantID)
	})
}

func (h *CategoryHandler) List(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		return h.service.List(c.Context(), c.tenantID)
	})
}

func (h *CategoryHandler) Get(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.GetByID(c.Context(), id, c.tenantID)
	})
}

func (h *CategoryHandler) Update(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		id, err := c.id("id")
		if err != nil {
			return nil, err
		}
		var req application.UpdateCategoryRequest
		if err := c.decode(&req); err != nil {
			return nil, err
		}
		return h.service.Update(c.Context(), id, c.tenantID, req)
	})
}
