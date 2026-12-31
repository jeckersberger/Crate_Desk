package httphandler

import (
	"bytes"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"io"
	"net/http"
)

func (h *CountHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	op, err := uuid.Parse(chi.URLParam(r, "operation_id"))
	if err != nil || op == uuid.Nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	var request rental.CountResolve
	outer := r.Clone(r.Context())
	outer.Header = r.Header.Clone()
	outer.Header.Del("Idempotency-Key")
	fields, err := decodeCountBody(outer, &request)
	if err != nil || fields["count_id"] == nil || fields["command"] == nil || bytes.Equal(bytes.TrimSpace(fields["command"]), []byte("null")) {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	nested := r.Clone(r.Context())
	nested.Body = io.NopCloser(bytes.NewReader(request.Command))
	if request.CountID == nil {
		var c rental.CountCreate
		fields, err = decodeCountBody(nested, &c)
		if err == nil {
			err = validateCountCreateFields(fields)
		}
	} else {
		var c rental.CountCommand
		fields, err = decodeCountBody(nested, &c)
		if err == nil {
			err = validateCountCommandFields(fields, c.Action)
		}
	}
	if err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	_, action, _, err := postgres.CountResolutionIdentity(claims.TenantID, claims.UserID, op, request)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" && !(claims.Role == "user" && action == "measure") {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	result, err := h.store.ResolveCount(r.Context(), claims.TenantID, claims.UserID, op, request)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
