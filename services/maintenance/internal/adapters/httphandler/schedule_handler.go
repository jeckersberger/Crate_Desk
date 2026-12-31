package httphandler

import (
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

type ScheduleHandler struct {
	service *application.ScheduleService
}

func NewScheduleHandler(service *application.ScheduleService) *ScheduleHandler {
	return &ScheduleHandler{service: service}
}

func (h *ScheduleHandler) List(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	p := pagination.Parse(r)
	filter := domain.ScheduleFilter{Page: p.Page, PerPage: p.PerPage}
	var err error
	if filter.EquipmentID, err = queryID(r, "equipment_id"); err != nil {
		return err
	}
	switch raw := r.URL.Query().Get("is_active"); raw {
	case "":
	case "true", "false":
		active := raw == "true"
		filter.Active = &active
	default:
		return errors.Wrap(errors.ErrBadRequest, "Ungültiger Filter is_active")
	}
	items, total, err := h.service.List(r.Context(), claims.TenantID, filter)
	if err != nil {
		return err
	}
	writePage(w, items, p, total)
	return nil
}

func (h *ScheduleHandler) Get(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	schedule, err := h.service.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		return err
	}
	response.Success(w, schedule)
	return nil
}

func (h *ScheduleHandler) Create(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	var req application.CreateScheduleRequest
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

func (h *ScheduleHandler) Update(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req application.UpdateScheduleRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	updated, err := h.service.Update(r.Context(), id, claims.TenantID, req)
	if err != nil {
		return err
	}
	response.Success(w, updated)
	return nil
}
