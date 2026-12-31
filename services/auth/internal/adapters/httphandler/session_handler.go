package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// ListSessions handles GET /api/v1/auth/sessions for the signed-in user.
func (h *AuthHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	sessions, err := h.authService.ListSessions(r.Context(), claims.UserID, application.SessionIDFromClaims(claims))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, sessions)
}

// RevokeSession handles DELETE /api/v1/auth/sessions/{id} for an own session.
func (h *AuthHandler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	sessionID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if err := h.authService.RevokeSession(r.Context(), claims.UserID, sessionID); err != nil {
		errors.HandleError(w, err)
		return
	}
	response.NoContent(w)
}

// RevokeOtherSessions handles POST /api/v1/auth/sessions/revoke-others.
func (h *AuthHandler) RevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	count, err := h.authService.RevokeOtherSessions(r.Context(), claims.UserID, application.SessionIDFromClaims(claims))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, map[string]int64{"revoked": count})
}

// Version handles GET /api/v1/system/version.
func Version(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		response.Success(w, map[string]string{"version": version})
	}
}
