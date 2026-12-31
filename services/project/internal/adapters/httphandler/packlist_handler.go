package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
)

type PacklistHandler struct {
	packlistService *application.PacklistService
	logger          zerolog.Logger
}

func NewPacklistHandler(packlistService *application.PacklistService, logger zerolog.Logger) *PacklistHandler {
	return &PacklistHandler{
		packlistService: packlistService,
		logger:          logger.With().Str("handler", "packlist").Logger(),
	}
}

func (h *PacklistHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.CreatePacklistRequest
	if err := decodePackingBody(r, &req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	op, err := operationID(r, req.OperationID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	req.OperationID = op
	created, err := h.packlistService.CreatePackingHeader(r.Context(), claims.TenantID, claims.UserID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, created)
}

func (h *PacklistHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	project, err := optionalReservationFilter(r, "project_id")
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if project != nil {
		items, err := h.packlistService.ListByProject(r.Context(), claims.TenantID, *project)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		response.Success(w, items)
		return
	}
	packlists, err := h.packlistService.List(r.Context(), claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, packlists)
}

func (h *PacklistHandler) Get(w http.ResponseWriter, r *http.Request) {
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

	pl, err := h.packlistService.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, pl)
}

func (h *PacklistHandler) ListByProject(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	projectID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	items, err := h.packlistService.ListByProject(r.Context(), claims.TenantID, projectID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, items)
}

func (h *PacklistHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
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

	var req application.UpdatePacklistStatusRequest
	if err := decodePackingBody(r, &req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	op, err := operationID(r, req.OperationID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	req.OperationID = op
	ack, err := h.packlistService.UpdatePackingHeader(r.Context(), r.Header.Get("Authorization"), claims.TenantID, id, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, ack)
}

func (h *PacklistHandler) GetItems(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	packlistID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	items, err := h.packlistService.PackingItems(r.Context(), r.Header.Get("Authorization"), claims.TenantID, packlistID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, items)
}

func (h *PacklistHandler) GetSummary(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	packlistID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	summary, err := h.packlistService.PackingSummary(r.Context(), r.Header.Get("Authorization"), claims.TenantID, packlistID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, summary)
}
