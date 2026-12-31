package httphandler

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/application"
)

// KPIHandler handles KPI snapshot HTTP endpoints.
type KPIHandler struct {
	service *application.KPIService
	logger  zerolog.Logger
}

// NewKPIHandler creates a new KPIHandler.
func NewKPIHandler(service *application.KPIService, logger zerolog.Logger) *KPIHandler {
	return &KPIHandler{
		service: service,
		logger:  logger.With().Str("handler", "kpi").Logger(),
	}
}

// GetLatest handles GET /api/v1/reporting/kpis — latest KPI snapshot.
func (h *KPIHandler) GetLatest(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	snap, err := h.service.GetLatest(r.Context(), claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, snap)
}

// GetHistory handles GET /api/v1/reporting/kpis/history?from=&to= — KPI history for charts.
func (h *KPIHandler) GetHistory(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")

	items, err := h.service.GetHistory(r.Context(), claims.TenantID, from, to)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, items)
}

// Refresh handles POST /api/v1/reporting/kpis/refresh — rechnet den heutigen Tageswert neu.
func (h *KPIHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	snap, err := h.service.Refresh(r.Context(), claims.TenantID, r.Header.Get("Authorization"))
	if err != nil {
		h.logger.Error().Err(err).Msg("KPI refresh failed")
		errors.HandleError(w, err)
		return
	}

	response.Success(w, snap)
}
