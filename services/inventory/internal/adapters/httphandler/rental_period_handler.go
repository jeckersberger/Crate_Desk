package httphandler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

// PeriodCommand moves a project's material to new times. Conflicts are a normal
// answer: nothing changed and the list says what is in the way.
func (h *RentalHandler) PeriodCommand(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	var command rental.PeriodCommand
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&command) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	result, err := h.store.ExecutePeriod(r.Context(), claims.TenantID, claims.UserID, command, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

// LateReturns lists material this project needs and another one has not returned.
func (h *RentalHandler) LateReturns(w http.ResponseWriter, r *http.Request) {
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
	result, err := h.store.LateReturns(r.Context(), claims.TenantID, id)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
