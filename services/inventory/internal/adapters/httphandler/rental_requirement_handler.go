package httphandler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

func (h *RentalHandler) RequirementCommand(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	var c rental.RequirementCommand
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	result, err := h.store.ExecuteRequirement(r.Context(), claims.TenantID, claims.UserID, c, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *RentalHandler) Requirements(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	parse := func(key string) (*uuid.UUID, error) {
		value := r.URL.Query().Get(key)
		if value == "" {
			return nil, nil
		}
		id, err := uuid.Parse(value)
		if err != nil || id == uuid.Nil {
			return nil, apperrors.ErrBadRequest
		}
		return &id, nil
	}
	project, err := parse("project_id")
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	equipment, err := parse("equipment_id")
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if project != nil {
		if err := h.verifyReference(r.Context(), r.Header.Get("Authorization"), claims.TenantID, "project_exists", *project); err != nil {
			apperrors.HandleError(w, err)
			return
		}
	}
	result, err := h.store.ListRequirements(r.Context(), claims.TenantID, project, equipment)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
