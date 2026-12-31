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

type TaskHandler struct {
	service *application.TaskService
}

func NewTaskHandler(service *application.TaskService) *TaskHandler {
	return &TaskHandler{service: service}
}

func taskFilter(r *http.Request, p pagination.Params) (domain.TaskFilter, error) {
	query := r.URL.Query()
	filter := domain.TaskFilter{
		Page: p.Page, PerPage: p.PerPage,
		Status: query.Get("status"), TaskType: query.Get("task_type"), State: query.Get("state"),
	}
	if filter.Status != "" && !domain.ValidTaskStatus(filter.Status) {
		return filter, domain.ErrInvalidStatus
	}
	if filter.TaskType != "" && !domain.ValidTaskType(filter.TaskType) {
		return filter, domain.ErrInvalidTaskType
	}
	if filter.State != "" && filter.State != "open" && filter.State != "closed" {
		return filter, errors.Wrap(errors.ErrBadRequest, "Ungültiger Filter state")
	}
	var err error
	if filter.EquipmentID, err = queryID(r, "equipment_id"); err != nil {
		return filter, err
	}
	filter.ScheduleID, err = queryID(r, "schedule_id")
	return filter, err
}

func (h *TaskHandler) List(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	p := pagination.Parse(r)
	filter, err := taskFilter(r, p)
	if err != nil {
		return err
	}
	items, total, err := h.service.List(r.Context(), claims.TenantID, filter)
	if err != nil {
		return err
	}
	writePage(w, items, p, total)
	return nil
}

func (h *TaskHandler) Get(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	task, err := h.service.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		return err
	}
	response.Success(w, task)
	return nil
}

func (h *TaskHandler) Create(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	var req application.CreateTaskRequest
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

func (h *TaskHandler) Update(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req application.UpdateTaskRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	updated, err := h.service.Update(r.Context(), id, actor(r, claims), req)
	if err != nil {
		return err
	}
	response.Success(w, updated)
	return nil
}

func (h *TaskHandler) Complete(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req application.CompleteTaskRequest
	if err := decodeOptional(r, &req); err != nil {
		return err
	}
	task, err := h.service.Complete(r.Context(), id, actor(r, claims), req)
	if err != nil {
		return err
	}
	response.Success(w, task)
	return nil
}

func (h *TaskHandler) Delete(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := h.service.Delete(r.Context(), id, actor(r, claims)); err != nil {
		return err
	}
	response.Success(w, map[string]string{"message": "Aufgabe gelöscht"})
	return nil
}

func (h *TaskHandler) ListLogs(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	taskID, err := pathID(r, "id")
	if err != nil {
		return err
	}
	p := pagination.Parse(r)
	items, total, err := h.service.ListLogs(r.Context(), taskID, claims.TenantID, domain.LogFilter{Page: p.Page, PerPage: p.PerPage})
	if err != nil {
		return err
	}
	writePage(w, items, p, total)
	return nil
}

// RepairCosts handles GET /api/v1/maintenance-tasks/report?from&to.
func (h *TaskHandler) RepairCosts(w http.ResponseWriter, r *http.Request, claims *middleware.Claims) error {
	costs, err := h.service.RepairCosts(r.Context(), claims.TenantID, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		return err
	}
	response.Success(w, costs)
	return nil
}
