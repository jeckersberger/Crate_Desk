package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	commonerrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

type BookingRequestHandler struct {
	service *application.BookingRequestService
	logger  zerolog.Logger
}

func NewBookingRequestHandler(service *application.BookingRequestService, logger zerolog.Logger) *BookingRequestHandler {
	return &BookingRequestHandler{service: service, logger: logger.With().Str("handler", "booking_request").Logger()}
}

func decodeBookingJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return stderrors.New("multiple JSON values")
	}
	return nil
}

func writeBookingError(w http.ResponseWriter, err error) {
	switch {
	case stderrors.Is(err, domain.ErrAssignmentNotFound), stderrors.Is(err, domain.ErrCrewMemberNotFound), stderrors.Is(err, domain.ErrBookingRequestNotFound):
		response.Error(w, http.StatusNotFound, "BOOKING_NOT_FOUND", "Buchungsanfrage nicht gefunden")
	case stderrors.Is(err, domain.ErrBookingRequestExpired):
		response.Error(w, http.StatusGone, "BOOKING_EXPIRED", "Buchungsanfrage ist abgelaufen")
	case stderrors.Is(err, domain.ErrBookingAlreadyPending):
		response.Error(w, http.StatusConflict, "BOOKING_PENDING", "Für diesen Einsatz besteht bereits eine offene Anfrage")
	case stderrors.Is(err, domain.ErrBookingAlreadyAnswered):
		response.Error(w, http.StatusConflict, "BOOKING_ANSWERED", "Buchungsanfrage wurde bereits beantwortet")
	case stderrors.Is(err, domain.ErrBookingWithdrawn):
		response.Error(w, http.StatusConflict, "BOOKING_WITHDRAWN", "Buchungsanfrage wurde zurückgezogen")
	case stderrors.Is(err, domain.ErrCrewMemberInactive):
		commonerrors.HandleError(w, err)
	case stderrors.Is(err, domain.ErrBookingEmailRequired):
		response.Error(w, http.StatusUnprocessableEntity, "BOOKING_EMAIL_REQUIRED", "Beim Crew-Mitglied fehlt eine gültige E-Mail-Adresse")
	case stderrors.Is(err, domain.ErrInvalidBookingRequest):
		response.Error(w, http.StatusBadRequest, "INVALID_BOOKING_REQUEST", "Ungültige Buchungsanfrage")
	case stderrors.Is(err, domain.ErrInvalidBookingResponse):
		response.Error(w, http.StatusBadRequest, "INVALID_BOOKING_RESPONSE", "Ungültige Antwort")
	default:
		response.Error(w, http.StatusInternalServerError, "BOOKING_FAILED", "Buchungsanfrage konnte nicht verarbeitet werden")
	}
}

func (h *BookingRequestHandler) Create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		commonerrors.HandleError(w, commonerrors.ErrUnauthorized)
		return
	}
	var req application.CreateBookingRequest
	if err := decodeBookingJSON(r, &req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_BOOKING_REQUEST", "Ungültige Buchungsanfrage")
		return
	}
	result, err := h.service.Create(r.Context(), claims.TenantID, req)
	if err != nil {
		writeBookingError(w, err)
		return
	}
	response.Created(w, result)
}

func (h *BookingRequestHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		commonerrors.HandleError(w, commonerrors.ErrUnauthorized)
		return
	}
	items, err := h.service.List(r.Context(), claims.TenantID)
	if err != nil {
		h.logger.Error().Err(err).Msg("failed to list booking requests")
		writeBookingError(w, err)
		return
	}
	// Everybody may see who has answered; the private address is for the planners.
	if claims.Role != "admin" && claims.Role != "manager" {
		for _, item := range items {
			item.CrewMemberEmail = ""
		}
	}
	response.Success(w, items)
}

func (h *BookingRequestHandler) Details(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	details, err := h.service.Details(r.Context(), chi.URLParam(r, "token"))
	if err != nil {
		writeBookingError(w, err)
		return
	}
	response.Success(w, details)
}

func (h *BookingRequestHandler) Respond(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req application.RespondBookingRequest
	if err := decodeBookingJSON(r, &req); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_BOOKING_RESPONSE", "Ungültige Antwort")
		return
	}
	result, err := h.service.Respond(r.Context(), chi.URLParam(r, "token"), req)
	if err != nil {
		writeBookingError(w, err)
		return
	}
	response.Success(w, result)
}
