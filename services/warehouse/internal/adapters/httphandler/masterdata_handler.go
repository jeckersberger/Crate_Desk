package httphandler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/application"
)

// change reads tenant, id and body of a change request, or answers the error.
func change(w http.ResponseWriter, r *http.Request, body any) (tenant, id uuid.UUID, ok bool) {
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
	if err := json.NewDecoder(r.Body).Decode(body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Die Angaben sind unvollständig oder ungültig. Bitte die Eingaben prüfen."))
		return
	}
	return claims.TenantID, id, true
}

// Update changes or deactivates a warehouse.
func (h *WarehouseHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req application.UpdateWarehouseRequest
	tenant, id, ok := change(w, r, &req)
	if !ok {
		return
	}
	req.Authorization = r.Header.Get("Authorization")
	updated, err := h.warehouseService.Update(r.Context(), id, tenant, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, updated)
}

// Update changes a rack.
func (h *RackHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req application.UpdateRackRequest
	tenant, id, ok := change(w, r, &req)
	if !ok {
		return
	}
	updated, err := h.rackService.Update(r.Context(), id, tenant, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, updated)
}

// Update renames, moves or activates/deactivates a stock location.
func (h *LocationHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req application.UpdateLocationRequest
	tenant, id, ok := change(w, r, &req)
	if !ok {
		return
	}
	req.Authorization = r.Header.Get("Authorization")
	updated, err := h.locationService.Update(r.Context(), id, tenant, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, updated)
}

// Directory returns all places with rack, zone and warehouse names in one answer.
func (h *LocationHandler) Directory(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	places, err := h.locationService.Directory(r.Context(), claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, places)
}
