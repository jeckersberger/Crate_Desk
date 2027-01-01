package httphandler

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type ProjectHandler struct {
	projectService *application.ProjectService
	logger         zerolog.Logger
	rentalCore     RentalCore
	creations      *application.ProjectCreationService
	checklists     *application.ProjectChecklistService
}

func NewProjectHandler(projectService *application.ProjectService, logger zerolog.Logger, core ...RentalCore) *ProjectHandler {
	h := &ProjectHandler{
		projectService: projectService,
		logger:         logger.With().Str("handler", "project").Logger(),
	}
	if len(core) > 0 {
		h.rentalCore = core[0]
	}
	return h
}

func (h *ProjectHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	p := pagination.Parse(r)
	q := r.URL.Query()

	ids, err := pagination.ParseIDs(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	filter := domain.ProjectFilter{
		Page:    p.Page,
		PerPage: p.PerPage,
		IDs:     ids,
	}
	if v := q.Get("status"); v != "" {
		filter.Status = &v
	}
	if v := q.Get("search"); v != "" {
		filter.Search = &v
	}
	if v := domain.ProjectView(q.Get("view")); v != "" {
		if !v.Valid() {
			errors.HandleError(w, errors.ErrBadRequest)
			return
		}
		filter.View = v
	}
	if v := q.Get("customer_id"); v != "" {
		customer, err := parseUUID(v)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		filter.CustomerID = &customer
	}

	items, total, err := h.projectService.List(r.Context(), claims.TenantID, filter)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.SuccessWithMeta(w, items, response.Meta{
		Page:    p.Page,
		PerPage: p.PerPage,
		Total:   total,
	})
}

func (h *ProjectHandler) Get(w http.ResponseWriter, r *http.Request) {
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

	project, err := h.projectService.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, project)
}

func (h *ProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.CreateProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	created, err := h.projectService.Create(r.Context(), claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, created)
}

func (h *ProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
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

	var req application.UpdateProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	var updated struct {
		*domain.Project
		Material *application.MaterialShift `json:"material,omitempty"`
	}
	err = h.mutateProject(r, id, claims.TenantID, req.Status, req.OperationID, false, func(ctx context.Context) error {
		stored, updateErr := h.projectService.GetByID(ctx, id, claims.TenantID)
		if updateErr != nil {
			return updateErr
		}
		before := *stored
		if updated.Project, updateErr = h.projectService.Update(ctx, id, claims.TenantID, req); updateErr != nil {
			return updateErr
		}
		// Closed projects have nothing left to move.
		if closesProject(updated.Status) {
			return nil
		}
		core, _ := h.rentalCore.(application.PeriodCore)
		updated.Material, updateErr = h.projectService.ShiftMaterial(ctx, r.Header.Get("Authorization"), core, &before, updated.Project)
		return updateErr
	})
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, updated)
}

func (h *ProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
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

	if err := h.mutateProject(r, id, claims.TenantID, nil, uuid.Nil, true, func(ctx context.Context) error {
		return h.projectService.Delete(ctx, id, claims.TenantID)
	}); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

func (h *ProjectHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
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

	var req application.UpdateProjectStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	if err := h.mutateProject(r, id, claims.TenantID, &req.Status, req.OperationID, false, func(ctx context.Context) error {
		return h.projectService.UpdateStatus(ctx, id, claims.TenantID, req)
	}); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

func (h *ProjectHandler) Search(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	query := r.URL.Query().Get("q")
	if query == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Suchbegriff (q) ist erforderlich"))
		return
	}

	p := pagination.Parse(r)

	items, total, err := h.projectService.Search(r.Context(), claims.TenantID, query, p.Page, p.PerPage)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.SuccessWithMeta(w, items, response.Meta{
		Page:    p.Page,
		PerPage: p.PerPage,
		Total:   total,
	})
}

// --- Calendar endpoints ---

func (h *ProjectHandler) GetCalendar(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" || to == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "from und to Parameter sind erforderlich (YYYY-MM-DD)"))
		return
	}

	events, err := h.projectService.GetCalendar(r.Context(), claims.TenantID, from, to)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, events)
}

func (h *ProjectHandler) ExportICS(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" || to == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "from und to Parameter sind erforderlich (YYYY-MM-DD)"))
		return
	}

	icsData, err := h.projectService.ExportICS(r.Context(), claims.TenantID, from, to)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\"cratedesk-calendar.ics\"")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(icsData))
}
