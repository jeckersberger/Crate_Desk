package httphandler

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// TaskHandler serves /api/v1/tasks. Who may do what depends on the single task
// and is decided in the service.
type TaskHandler struct{ tasks *application.TaskService }

func NewTaskHandler(tasks *application.TaskService) *TaskHandler { return &TaskHandler{tasks: tasks} }

// Routes registers the endpoints behind the JWT middleware.
func (h *TaskHandler) Routes(r chi.Router) {
	r.Route("/api/v1/tasks", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/{id}", h.get)
		r.Put("/{id}", h.update)
		r.Patch("/{id}/status", h.setStatus)
		r.Delete("/{id}", h.delete)
	})
}

func taskActor(r *http.Request) (domain.TaskActor, error) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		return domain.TaskActor{}, errors.ErrUnauthorized
	}
	return domain.TaskActor{TenantID: claims.TenantID, UserID: claims.UserID, Role: claims.Role, Email: claims.Email,
		Authorization: r.Header.Get("Authorization")}, nil
}

func taskScope(r *http.Request) (actor domain.TaskActor, id uuid.UUID, err error) {
	if actor, err = taskActor(r); err != nil {
		return actor, id, err
	}
	id, err = parseUUID(chi.URLParam(r, "id"))
	return actor, id, err
}

func decodeTask(r *http.Request, target any) error {
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		return errors.Wrap(errors.ErrBadRequest, "Die Angaben konnten nicht gelesen werden.")
	}
	return nil
}

func respondTask(w http.ResponseWriter, task *domain.Task, err error) {
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, task)
}

func (h *TaskHandler) list(w http.ResponseWriter, r *http.Request) {
	actor, err := taskActor(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	query, page := r.URL.Query(), pagination.Parse(r)
	filter := domain.TaskFilter{View: query.Get("view"), Search: strings.TrimSpace(query.Get("q")), Page: page.Page, PerPage: page.PerPage}
	if raw := query.Get("project_id"); raw != "" {
		project, err := parseUUID(raw)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		filter.ProjectID = &project
	}
	if raw := query.Get("customer_id"); raw != "" {
		customer, err := parseUUID(raw)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		filter.CustomerID = &customer
	}
	filter.From, filter.To = query.Get("from"), query.Get("to")
	for _, day := range []string{filter.From, filter.To} {
		if _, err := time.Parse(time.DateOnly, day); day != "" && err != nil {
			errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Bitte gültige Datumsangaben eintragen (JJJJ-MM-TT)."))
			return
		}
	}
	tasks, total, err := h.tasks.List(r.Context(), actor, filter)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, tasks, response.Meta{Page: page.Page, PerPage: page.PerPage, Total: total})
}

func (h *TaskHandler) get(w http.ResponseWriter, r *http.Request) {
	actor, id, err := taskScope(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	task, err := h.tasks.Get(r.Context(), actor, id)
	respondTask(w, task, err)
}

func (h *TaskHandler) create(w http.ResponseWriter, r *http.Request) {
	actor, err := taskActor(r)
	var req application.TaskRequest
	if err == nil {
		err = decodeTask(r, &req)
	}
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	task, err := h.tasks.Create(r.Context(), actor, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Created(w, task)
}

func (h *TaskHandler) update(w http.ResponseWriter, r *http.Request) {
	actor, id, err := taskScope(r)
	var req application.TaskRequest
	if err == nil {
		err = decodeTask(r, &req)
	}
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	task, err := h.tasks.Update(r.Context(), actor, id, req)
	respondTask(w, task, err)
}

func (h *TaskHandler) setStatus(w http.ResponseWriter, r *http.Request) {
	actor, id, err := taskScope(r)
	var req application.TaskStatusRequest
	if err == nil {
		err = decodeTask(r, &req)
	}
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	task, err := h.tasks.SetStatus(r.Context(), actor, id, req)
	respondTask(w, task, err)
}

func (h *TaskHandler) delete(w http.ResponseWriter, r *http.Request) {
	actor, id, err := taskScope(r)
	if err == nil {
		err = h.tasks.Delete(r.Context(), actor, id)
	}
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.NoContent(w)
}
