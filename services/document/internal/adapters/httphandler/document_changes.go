package httphandler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/document/internal/application"
)

// Update handles PUT /api/v1/documents/{id} for drafts.
func (h *DocumentHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req application.CreateDocumentRequest
	h.change(w, r, &req, func(claims *middleware.Claims, id string) (any, error) {
		documentID, err := parseUUID(id)
		if err != nil {
			return nil, err
		}
		return h.documentService.Update(r.Context(), documentID, claims.TenantID, req)
	})
}

// ChangeStatus handles POST /api/v1/documents/{id}/status.
func (h *DocumentHandler) ChangeStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	h.change(w, r, &req, func(claims *middleware.Claims, id string) (any, error) {
		documentID, err := parseUUID(id)
		if err != nil {
			return nil, err
		}
		return h.documentService.ChangeStatus(r.Context(), documentID, claims.TenantID, req.Status)
	})
}

func (h *DocumentHandler) change(w http.ResponseWriter, r *http.Request, body any, apply func(*middleware.Claims, string) (any, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	if err := json.NewDecoder(r.Body).Decode(body); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}
	result, err := apply(claims, chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
