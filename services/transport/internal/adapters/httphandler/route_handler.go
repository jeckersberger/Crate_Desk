package httphandler

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/application"
)

// RouteHandler handles route planning and its access key.
type RouteHandler struct {
	routes *application.RouteService
	// credential admits the web shop, where nobody is logged in; empty closes it.
	credential string
}

// NewRouteHandler creates a new RouteHandler.
func NewRouteHandler(routes *application.RouteService) *RouteHandler {
	return &RouteHandler{routes: routes}
}

// WithCredential opens the distance for the web shop to the other services.
func (h *RouteHandler) WithCredential(credential string) *RouteHandler {
	h.credential = credential
	return h
}

// Settings handles GET /api/v1/transport-orders/route-settings.
func (h *RouteHandler) Settings(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		return h.routes.Settings(r.Context(), r.tenantID)
	})
}

// SaveKey handles PUT /api/v1/transport-orders/route-settings.
func (h *RouteHandler) SaveKey(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		var in application.RouteKeyInput
		if err := r.decode(&in); err != nil {
			return nil, err
		}
		return h.routes.SaveKey(r.Context(), r.tenantID, in)
	})
}

// RemoveKey handles DELETE /api/v1/transport-orders/route-settings.
func (h *RouteHandler) RemoveKey(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		return h.routes.RemoveKey(r.Context(), r.tenantID)
	})
}

// Plan handles POST /api/v1/transport-orders/route. It stores nothing; the
// addresses travel in the body to keep them out of access logs.
func (h *RouteHandler) Plan(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		var in application.RouteInput
		if err := r.decode(&in); err != nil {
			return nil, err
		}
		return h.routes.Plan(r.Context(), r.tenantID, in)
	})
}

// Distance handles POST /internal/v1/shop/distance: how far the web shop has to
// drive. It answers with nothing but the kilometres.
func (h *RouteHandler) Distance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TenantID uuid.UUID `json:"tenant_id"`
		From     string    `json:"from"`
		To       string    `json:"to"`
	}
	if err := (request{Request: r}).decode(&in); err != nil {
		errors.HandleError(w, err)
		return
	}
	route, err := h.routes.Plan(r.Context(), in.TenantID, application.RouteInput{From: in.From, To: in.To})
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, map[string]float64{"distance_km": route.DistanceKm})
}
