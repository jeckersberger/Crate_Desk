package httphandler

import (
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
)

// DashboardHandler liefert Kennzahlen und Verleihsperren.
type DashboardHandler struct {
	service *application.DashboardService
}

func NewDashboardHandler(service *application.DashboardService) *DashboardHandler {
	return &DashboardHandler{service: service}
}

// Get handles GET /api/v1/maintenance/dashboard.
func (h *DashboardHandler) Get(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	dashboard, err := h.service.Load(r.Context(), actor(r, claims))
	if err != nil {
		return err
	}
	response.Success(w, dashboard)
	return nil
}
