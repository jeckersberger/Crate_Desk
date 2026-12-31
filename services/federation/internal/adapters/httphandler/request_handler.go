package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/application"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

// RequestHandler handles federation request HTTP endpoints.
type RequestHandler struct {
	requestService *application.RequestService
	logger         zerolog.Logger
}

// NewRequestHandler creates a new RequestHandler.
func NewRequestHandler(
	requestService *application.RequestService,
	logger zerolog.Logger,
) *RequestHandler {
	return &RequestHandler{
		requestService: requestService,
		logger:         logger.With().Str("handler", "request").Logger(),
	}
}

// ---------------------------------------------------------------------------
// Endpoints
// ---------------------------------------------------------------------------

// Create handles POST /api/v1/federation-requests — Request erstellen.
func (h *RequestHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.SubRentalInput
	if err := decodeBody(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}

	fedReq, err := h.requestService.Create(r.Context(), callerFrom(r, claims), req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, fedReq)
}

// List handles GET /api/v1/federation-requests — Alle Requests auflisten.
func (h *RequestHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	p := pagination.Parse(r)
	q := r.URL.Query()

	filter := domain.RequestFilter{
		Page:    p.Page,
		PerPage: p.PerPage,
	}

	if v := q.Get("partner_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige partner_id"))
			return
		}
		filter.PartnerID = &id
	}
	if v := q.Get("project_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige project_id"))
			return
		}
		filter.ProjectID = &id
	}
	if v := q.Get("status"); v != "" {
		filter.Status = &v
	}

	items, total, err := h.requestService.List(r.Context(), claims.TenantID, filter)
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

// Get handles GET /api/v1/federation-requests/{id} — Request abrufen.
func (h *RequestHandler) Get(w http.ResponseWriter, r *http.Request) {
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

	fedReq, err := h.requestService.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, fedReq)
}

// Update handles PUT /api/v1/federation-requests/{id} — Request aktualisieren.
func (h *RequestHandler) Update(w http.ResponseWriter, r *http.Request) {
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

	var req application.UpdateSubRentalInput
	if err := decodeBody(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}

	fedReq, err := h.requestService.Update(r.Context(), callerFrom(r, claims), id, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, fedReq)
}

// ChangeStatus handles PATCH /api/v1/federation-requests/{id}/status.
func (h *RequestHandler) ChangeStatus(w http.ResponseWriter, r *http.Request) {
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

	var req application.ChangeStatusInput
	if err := decodeBody(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}

	fedReq, err := h.requestService.ChangeStatus(r.Context(), callerFrom(r, claims), id, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, fedReq)
}

func callerFrom(r *http.Request, claims *middleware.Claims) application.Caller {
	return application.Caller{
		TenantID:      claims.TenantID,
		Actor:         domain.Actor{ID: claims.UserID, Name: claims.Email},
		Authorization: r.Header.Get("Authorization"),
	}
}
