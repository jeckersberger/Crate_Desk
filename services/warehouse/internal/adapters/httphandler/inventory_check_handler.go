package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/application"
)

// InventoryCheckHandler handles inventory check HTTP endpoints.
type InventoryCheckHandler struct {
	checkService *application.InventoryCheckService
	logger       zerolog.Logger
}

// NewInventoryCheckHandler creates a new InventoryCheckHandler.
func NewInventoryCheckHandler(
	checkService *application.InventoryCheckService,
	logger zerolog.Logger,
) *InventoryCheckHandler {
	return &InventoryCheckHandler{
		checkService: checkService,
		logger:       logger.With().Str("handler", "inventory_check").Logger(),
	}
}

// List returns a paginated list of inventory checks for the current tenant.
func (h *InventoryCheckHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	p := pagination.Parse(r)

	items, total, err := h.checkService.List(r.Context(), claims.TenantID, p.Page, p.PerPage)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.SuccessWithMeta(w, items, response.Meta{
		Page:    p.Page,
		PerPage: p.PerPage,
		Total:   total,
	})
}

// Legacy presence checks cannot establish or reconcile quantitative stock.
func (h *InventoryCheckHandler) Create(w http.ResponseWriter, r *http.Request) {
	rejectPresenceCheckWrite(w, r)
}

// Complete finalises an inventory check.
func (h *InventoryCheckHandler) Complete(w http.ResponseWriter, r *http.Request) {
	rejectPresenceCheckWrite(w, r)
}

// ScanItem registers a scanned equipment item in an inventory check.
func (h *InventoryCheckHandler) ScanItem(w http.ResponseWriter, r *http.Request) {
	rejectPresenceCheckWrite(w, r)
}

func rejectPresenceCheckWrite(w http.ResponseWriter, r *http.Request) {
	if middleware.GetClaims(r.Context()) == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	errors.HandleError(w, errors.New("QUANTITATIVE_COUNT_REQUIRED", "Diese ältere Anwesenheitsprüfung enthält keine verlässlichen Sollmengen. Bitte eine Mengeninventur unter /api/v1/stock-counts starten. Vorhandene Protokolle bleiben lesbar.", http.StatusConflict))
}

// GetResult returns the full result (check + items) of an inventory check.
func (h *InventoryCheckHandler) GetResult(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	result, err := h.checkService.GetResult(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, result)
}
