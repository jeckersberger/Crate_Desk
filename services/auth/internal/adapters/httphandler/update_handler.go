package httphandler

import (
	"context"
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// UpdateSearch reports and repeats the search for new versions.
type UpdateSearch interface {
	Status() application.UpdateStatus
	Check(context.Context) application.UpdateStatus
}

// UpdateHandler serves the software version page.
type UpdateHandler struct{ search UpdateSearch }

// NewUpdateHandler creates the handler.
func NewUpdateHandler(search UpdateSearch) *UpdateHandler { return &UpdateHandler{search: search} }

// Status handles GET /api/v1/system/update.
func (h *UpdateHandler) Status(w http.ResponseWriter, r *http.Request) {
	if updateAdmin(w, r) {
		response.Success(w, h.search.Status())
	}
}

// Check handles POST /api/v1/system/update/check. It searches only; nothing is installed.
func (h *UpdateHandler) Check(w http.ResponseWriter, r *http.Request) {
	if updateAdmin(w, r) {
		response.Success(w, h.search.Check(r.Context()))
	}
}

func updateAdmin(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		response.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "Anmeldung erforderlich")
		return false
	}
	if claims.Role != "admin" {
		response.Error(w, http.StatusForbidden, "FORBIDDEN", "Nur Administratoren dürfen Updates sehen")
		return false
	}
	return true
}
