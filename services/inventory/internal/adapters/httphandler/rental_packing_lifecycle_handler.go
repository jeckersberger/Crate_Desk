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

func (h *RentalHandler) PackingLifecycleCommand(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	var c rental.PackingLifecycleCommand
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
	verifyPacking := func(ctx context.Context, packlist, project uuid.UUID, action, state string) error {
		return h.verifyPackingReference(ctx, r.Header.Get("Authorization"), claims.TenantID, packlist, project, action, state)
	}
	result, err := h.store.ExecutePackingLifecycle(r.Context(), claims.TenantID, claims.UserID, c, verify, verifyPacking)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
