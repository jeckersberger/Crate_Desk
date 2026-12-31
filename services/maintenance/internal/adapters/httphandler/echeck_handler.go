package httphandler

import (
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// ECheckHandler handles E-Check related HTTP endpoints.
type ECheckHandler struct {
	service *application.ECheckService
}

// NewECheckHandler creates a new ECheckHandler.
func NewECheckHandler(service *application.ECheckService) *ECheckHandler {
	return &ECheckHandler{service: service}
}

// Create handles POST /api/v1/maintenance/echeck.
func (h *ECheckHandler) Create(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	var req application.CreateECheckRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	created, err := h.service.Create(r.Context(), actor(r, claims), req)
	if err != nil {
		return err
	}
	response.Created(w, created)
	return nil
}

// Import handles POST /api/v1/maintenance/echeck/import.
func (h *ECheckHandler) Import(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	var req application.ECheckImportRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	results, err := h.service.Import(r.Context(), actor(r, claims), req)
	if err != nil {
		return err
	}
	response.Success(w, results)
	return nil
}

// Limits handles GET /api/v1/maintenance/echeck/limits.
func (h *ECheckHandler) Limits(w http.ResponseWriter, _ *http.Request, _ *middleware.Claims) error {
	response.Success(w, h.service.Limits())
	return nil
}

// List handles GET /api/v1/maintenance/echeck.
func (h *ECheckHandler) List(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	p := pagination.Parse(r)
	equipmentID, err := queryID(r, "equipment_id")
	if err != nil {
		return err
	}
	items, total, err := h.service.List(r.Context(), claims.TenantID,
		domain.ECheckFilter{Page: p.Page, PerPage: p.PerPage, EquipmentID: equipmentID})
	if err != nil {
		return err
	}
	writePage(w, items, p, total)
	return nil
}

// ListOverdue handles GET /api/v1/maintenance/echeck/overdue.
func (h *ECheckHandler) ListOverdue(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	items, err := h.service.ListOverdue(r.Context(), claims.TenantID)
	if err != nil {
		return err
	}
	response.Success(w, items)
	return nil
}

// ListByEquipment handles GET /api/v1/maintenance/echeck/{equipmentId}.
func (h *ECheckHandler) ListByEquipment(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	equipmentID, err := pathID(r, "equipmentId")
	if err != nil {
		return err
	}
	items, err := h.service.ListByEquipment(r.Context(), equipmentID, claims.TenantID)
	if err != nil {
		return err
	}
	response.Success(w, items)
	return nil
}
