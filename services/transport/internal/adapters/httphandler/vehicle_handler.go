package httphandler

import (
	"net/http"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/application"
)

// VehicleHandler handles vehicle-related HTTP endpoints.
type VehicleHandler struct {
	vehicles *application.VehicleService
}

// NewVehicleHandler creates a new VehicleHandler.
func NewVehicleHandler(vehicles *application.VehicleService) *VehicleHandler {
	return &VehicleHandler{vehicles: vehicles}
}

// Create handles POST /api/v1/vehicles.
func (h *VehicleHandler) Create(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusCreated, func(r request) (interface{}, error) {
		var in application.VehicleInput
		if err := r.decode(&in); err != nil {
			return nil, err
		}
		return h.vehicles.Create(r.Context(), r.tenantID, in)
	})
}

// List handles GET /api/v1/vehicles.
func (h *VehicleHandler) List(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		return h.vehicles.List(r.Context(), r.tenantID)
	})
}

// GetByID handles GET /api/v1/vehicles/{id}.
func (h *VehicleHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		id, err := r.id("id")
		if err != nil {
			return nil, err
		}
		return h.vehicles.GetByID(r.Context(), id, r.tenantID)
	})
}

// Update handles PUT /api/v1/vehicles/{id}.
func (h *VehicleHandler) Update(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		id, err := r.id("id")
		if err != nil {
			return nil, err
		}
		var in application.VehicleInput
		if err := r.decode(&in); err != nil {
			return nil, err
		}
		return h.vehicles.Update(r.Context(), id, r.tenantID, in)
	})
}

// ChangeStatus handles PATCH /api/v1/vehicles/{id}/status.
func (h *VehicleHandler) ChangeStatus(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		id, err := r.id("id")
		if err != nil {
			return nil, err
		}
		var in struct {
			Status string `json:"status"`
		}
		if err := r.decode(&in); err != nil {
			return nil, err
		}
		return h.vehicles.ChangeStatus(r.Context(), id, r.tenantID, in.Status)
	})
}

// Delete handles DELETE /api/v1/vehicles/{id}.
func (h *VehicleHandler) Delete(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		id, err := r.id("id")
		if err != nil {
			return nil, err
		}
		if err := h.vehicles.Delete(r.Context(), id, r.tenantID); err != nil {
			return nil, err
		}
		return map[string]string{"message": "Fahrzeug gelöscht"}, nil
	})
}
