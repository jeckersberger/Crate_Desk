package httphandler

import (
	"bytes"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/rs/zerolog"
	"io"
	"net/http"
)

type AvailabilityHandler struct {
	availabilityService *application.AvailabilityService
	logger              zerolog.Logger
}

func NewAvailabilityHandler(s *application.AvailabilityService, logger zerolog.Logger) *AvailabilityHandler {
	return &AvailabilityHandler{availabilityService: s, logger: logger}
}
func decodeAvailabilityBody(r *http.Request, target any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return apperrors.ErrBadRequest
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err = transferJSONValue(dec); err != nil {
		return apperrors.ErrBadRequest
	}
	if err = dec.Decode(new(any)); err != io.EOF {
		return apperrors.ErrBadRequest
	}
	dec = json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(target); err != nil {
		return apperrors.ErrBadRequest
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return apperrors.ErrBadRequest
	}
	return nil
}
func (h *AvailabilityHandler) CheckSingle(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var req application.AvailabilityRequest
	if err := decodeAvailabilityBody(r, &req); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.availabilityService.CheckSingle(r.Context(), claims.TenantID, req)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *AvailabilityHandler) CheckBatch(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var req application.BatchAvailabilityRequest
	if err := decodeAvailabilityBody(r, &req); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.availabilityService.CheckBatch(r.Context(), claims.TenantID, req)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func availabilityQuery(r *http.Request, categoryAllowed bool) error {
	for key, values := range r.URL.Query() {
		if len(values) != 1 || (key != "from" && key != "to" && !(categoryAllowed && key == "category_id")) {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}
func (h *AvailabilityHandler) ListAvailability(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if err := availabilityQuery(r, true); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	q := r.URL.Query()
	from, to, err := application.AvailabilityBounds(q.Get("from"), q.Get("to"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var category *uuid.UUID
	if values, exists := q["category_id"]; exists {
		id, err := uuid.Parse(values[0])
		if err != nil || id == uuid.Nil {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
		category = &id
	}
	result, err := h.availabilityService.GetTypeAvailability(r.Context(), claims.TenantID, from, to, category)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

// ListShortages reports equipment with more demand than rentable stock.
func (h *AvailabilityHandler) ListShortages(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if err := availabilityQuery(r, false); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	from, to, err := application.AvailabilityBounds(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.availabilityService.ListShortages(r.Context(), claims.TenantID, from, to)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *AvailabilityHandler) GetItemAvailability(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || id == uuid.Nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	if err = availabilityQuery(r, false); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	from, to, err := application.AvailabilityBounds(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.availabilityService.GetEquipmentAvailability(r.Context(), claims.TenantID, id, from, to)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
