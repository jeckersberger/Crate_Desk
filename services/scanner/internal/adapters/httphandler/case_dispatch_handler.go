package httphandler

import (
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"net/http"
)

func caseRequest(w http.ResponseWriter, r *http.Request, param string) (*middleware.Claims, uuid.UUID, bool) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return nil, uuid.Nil, false
	}
	if claims.Role != "admin" && claims.Role != "manager" && claims.Role != "user" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil || id == uuid.Nil || r.URL.RawQuery != "" {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return nil, uuid.Nil, false
	}
	return claims, id, true
}

func (h *ScanHandler) CaseDispatch(w http.ResponseWriter, r *http.Request) {
	claims, id, ok := caseRequest(w, r, "id")
	if !ok {
		return
	}
	var command rental.CaseDispatchCommand
	if err := decodeCaseMovement(r, &command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if value := r.Header.Get("Idempotency-Key"); value != "" && value != command.OperationID.String() {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	result, err := h.scanService.CaseDispatch(r.Context(), claims.TenantID, claims.UserID, id, command, r.Header.Get("Authorization"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *ScanHandler) ResolveCaseDispatch(w http.ResponseWriter, r *http.Request) {
	claims, id, ok := caseRequest(w, r, "operation_id")
	if !ok {
		return
	}
	var command rental.CaseDispatchResolve
	if err := decodeSessionEvidence(r, &command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if err := validateCaseMovementJSON(command.Command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if value := r.Header.Get("Idempotency-Key"); value != "" && value != id.String() {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	result, err := h.scanService.ResolveCaseDispatch(r.Context(), claims.TenantID, claims.UserID, id, command, r.Header.Get("Authorization"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
