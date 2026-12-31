package httphandler

import (
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// HoldHandler verwaltet Verleihsperren zu Reparaturen und E-Checks.
type HoldHandler struct {
	service *application.HoldService
}

func NewHoldHandler(service *application.HoldService) *HoldHandler {
	return &HoldHandler{service: service}
}

// List handles GET /api/v1/maintenance/holds?equipment_id=…
func (h *HoldHandler) List(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	equipmentID, err := queryID(r, "equipment_id")
	if err != nil {
		return err
	}
	if equipmentID == nil {
		return domain.ErrEquipmentRequired
	}
	locks, err := h.service.Device(r.Context(), actor(r, claims), *equipmentID)
	if err != nil {
		return err
	}
	response.Success(w, locks)
	return nil
}

// Set handles PUT /api/v1/maintenance/holds/{id}. Ohne quantity wird der ganze Bestand gesperrt.
func (h *HoldHandler) Set(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	referenceID, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req struct {
		Quantity *int `json:"quantity"`
	}
	if err := decodeOptional(r, &req); err != nil {
		return err
	}
	lock, err := h.service.Set(r.Context(), actor(r, claims), referenceID, req.Quantity)
	if err != nil {
		return err
	}
	response.Success(w, lock)
	return nil
}

// Release handles DELETE /api/v1/maintenance/holds/{id}.
func (h *HoldHandler) Release(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	referenceID, err := pathID(r, "id")
	if err != nil {
		return err
	}
	equipmentID, err := queryID(r, "equipment_id")
	if err != nil {
		return err
	}
	if err := h.service.Release(r.Context(), actor(r, claims), referenceID, equipmentID); err != nil {
		return err
	}
	response.NoContent(w)
	return nil
}
