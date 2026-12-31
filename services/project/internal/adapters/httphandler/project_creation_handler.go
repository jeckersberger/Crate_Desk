package httphandler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
)

// WithCreations enables copying projects and creating them from quotes.
func (h *ProjectHandler) WithCreations(service *application.ProjectCreationService) *ProjectHandler {
	h.creations = service
	return h
}

func (h *ProjectHandler) creationCaller(w http.ResponseWriter, r *http.Request) (application.Caller, error) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		return application.Caller{}, errors.ErrUnauthorized
	}
	if h.creations == nil {
		return application.Caller{}, errors.New("PROJECT_CREATION_UNAVAILABLE", "Projektübernahme ist momentan nicht verfügbar", http.StatusServiceUnavailable)
	}
	// Large projects need one booking per item, which exceeds the usual timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	return application.Caller{Tenant: claims.TenantID, User: claims.UserID, Auth: r.Header.Get("Authorization")}, nil
}

func (h *ProjectHandler) Copy(w http.ResponseWriter, r *http.Request) {
	caller, err := h.creationCaller(w, r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var req application.CopyProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}
	if req.OperationID, err = operationID(r, req.OperationID); err != nil {
		errors.HandleError(w, err)
		return
	}
	result, err := h.creations.Copy(r.Context(), caller, id, req)
	writeCreation(w, result, err)
}

func (h *ProjectHandler) CreateFromQuote(w http.ResponseWriter, r *http.Request) {
	caller, err := h.creationCaller(w, r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var req application.ProjectFromQuoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}
	result, err := h.creations.CreateFromQuote(r.Context(), caller, req)
	writeCreation(w, result, err)
}

func writeCreation(w http.ResponseWriter, result *application.CreationResponse, err error) {
	switch {
	case err != nil:
		errors.HandleError(w, err)
	case result.Created:
		response.Created(w, result)
	default:
		response.Success(w, result)
	}
}
