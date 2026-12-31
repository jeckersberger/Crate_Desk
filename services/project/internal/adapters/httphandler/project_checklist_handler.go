package httphandler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
)

// WithChecklists enables the shared project checklist.
func (h *ProjectHandler) WithChecklists(service *application.ProjectChecklistService) *ProjectHandler {
	h.checklists = service
	return h
}

func (h *ProjectHandler) checklistScope(r *http.Request) (tenant, user, project uuid.UUID, err error) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		return tenant, user, project, errors.ErrUnauthorized
	}
	if h.checklists == nil {
		return tenant, user, project, errors.New("CHECKLIST_UNAVAILABLE", "Checklisten sind momentan nicht verfügbar", http.StatusServiceUnavailable)
	}
	project, err = parseUUID(chi.URLParam(r, "id"))
	return claims.TenantID, claims.UserID, project, err
}

func (h *ProjectHandler) GetChecklist(w http.ResponseWriter, r *http.Request) {
	tenant, _, project, err := h.checklistScope(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	list, err := h.checklists.Get(r.Context(), tenant, project)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, list)
}

func (h *ProjectHandler) SaveChecklist(w http.ResponseWriter, r *http.Request) {
	tenant, user, project, err := h.checklistScope(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var req application.SaveChecklistRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}
	list, err := h.checklists.Save(r.Context(), tenant, user, project, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, list)
}
