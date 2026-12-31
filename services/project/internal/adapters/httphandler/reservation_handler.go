package httphandler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
)

type ReservationHandler struct {
	reservationService *application.ReservationService
	logger             zerolog.Logger
}

func NewReservationHandler(reservationService *application.ReservationService, logger zerolog.Logger) *ReservationHandler {
	return &ReservationHandler{
		reservationService: reservationService,
		logger:             logger.With().Str("handler", "reservation").Logger(),
	}
}

func (h *ReservationHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.CreateReservationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	op, err := operationID(r, req.OperationID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	req.OperationID = op
	created, err := h.reservationService.CreateAuthoritative(r.Context(), r.Header.Get("Authorization"), claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, created)
}

func (h *ReservationHandler) Get(w http.ResponseWriter, r *http.Request) {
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

	reservation, err := h.reservationService.GetAuthoritative(r.Context(), r.Header.Get("Authorization"), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, reservation)
}

func (h *ReservationHandler) List(w http.ResponseWriter, r *http.Request) {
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
	equipment, err := optionalReservationFilter(r, "equipment_id")
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	items, err := h.reservationService.ListAuthoritative(r.Context(), r.Header.Get("Authorization"), claims.TenantID, project, equipment)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, items)
}

func (h *ReservationHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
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

	var req application.UpdateReservationStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	op, err := operationID(r, req.OperationID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	req.OperationID = op
	ack, err := h.reservationService.UpdateAuthoritative(r.Context(), r.Header.Get("Authorization"), id, claims.TenantID, req, "status")
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, ack)
}

// UpdatePeriod gives a single reservation times that differ from its project.
func (h *ReservationHandler) UpdatePeriod(w http.ResponseWriter, r *http.Request) {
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
	var req application.UpdateReservationPeriodRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}
	if req.OperationID, err = operationID(r, req.OperationID); err != nil {
		errors.HandleError(w, err)
		return
	}
	changed, err := h.reservationService.ChangePeriod(r.Context(), r.Header.Get("Authorization"), id, claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, changed)
}

func optionalReservationFilter(r *http.Request, name string) (*uuid.UUID, error) {
	if !r.URL.Query().Has(name) {
		return nil, nil
	}
	id, err := parseUUID(r.URL.Query().Get(name))
	if err != nil || id == uuid.Nil {
		return nil, errors.ErrBadRequest
	}
	return &id, nil
}

// Cancellation retains reservation history and releases only its own allocation.
func (h *ReservationHandler) Cancel(w http.ResponseWriter, r *http.Request) {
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
	op, err := operationID(r, uuid.Nil)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	ack, err := h.reservationService.UpdateAuthoritative(r.Context(), r.Header.Get("Authorization"), id, claims.TenantID, application.UpdateReservationStatusRequest{OperationID: op, Status: "cancelled"}, "cancel")
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, ack)
}
