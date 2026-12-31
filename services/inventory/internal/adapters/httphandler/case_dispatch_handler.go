package httphandler

import (
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"net/http"
)

type CaseDispatchStore interface {
	CasePolicy(context.Context, uuid.UUID, uuid.UUID) (*rental.CasePolicy, error)
	CaseDispatch(context.Context, uuid.UUID, uuid.UUID) (*rental.CaseDispatch, error)
	CaseDispatchList(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID, int, int) ([]rental.CaseDispatch, int64, error)
	CaseDispatchHistory(context.Context, uuid.UUID, uuid.UUID, int, int) ([]rental.CaseDispatchReceipt, int64, error)
	ExecuteCaseDispatch(context.Context, uuid.UUID, uuid.UUID, *uuid.UUID, string, json.RawMessage, postgres.RentalVerifier) (*rental.CaseDispatchReceipt, error)
	ResolveCaseDispatch(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.CaseDispatchResolve) (*rental.CaseDispatchResolution, error)
}
type CaseDispatchHandler struct {
	store      CaseDispatchStore
	references *RentalHandler
}

func registerCaseDispatch(r chi.Router, store CaseDispatchStore, ref *RentalHandler) {
	h := &CaseDispatchHandler{store, ref}
	r.Get("/api/v1/flightcases/{id}/policy", h.Read)
	r.Post("/api/v1/flightcases/{id}/policy", h.Write)
	r.Get("/api/v1/flightcase-dispatches", h.Read)
	r.Get("/api/v1/flightcase-dispatches/{id}", h.Read)
	r.Get("/api/v1/flightcase-dispatches/{id}/history", h.Read)
	r.Post("/api/v1/flightcase-dispatches/create-commands", h.Write)
	r.Post("/api/v1/flightcase-dispatches/{id}/commands", h.Write)
	r.Post("/api/v1/flightcase-dispatches/operations/{operation_id}/resolve", h.Resolve)
}
func dispatchRole(role, action string) bool {
	return role == "admin" || role == "manager" || role == "user" && action != "create" && action != "policy"
}
func (h *CaseDispatchHandler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	page, size, err := transferPage(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	pattern := chi.RouteContext(r.Context()).RoutePattern()
	var data any
	var total int64
	var id uuid.UUID
	if pattern != "/api/v1/flightcase-dispatches" {
		id, err = stockEquipmentID(r)
		if err != nil {
			apperrors.HandleError(w, err)
			return
		}
	}
	switch pattern {
	case "/api/v1/flightcases/{id}/policy":
		data, err = h.store.CasePolicy(r.Context(), claims.TenantID, id)
	case "/api/v1/flightcase-dispatches/{id}":
		data, err = h.store.CaseDispatch(r.Context(), claims.TenantID, id)
	case "/api/v1/flightcase-dispatches/{id}/history":
		data, total, err = h.store.CaseDispatchHistory(r.Context(), claims.TenantID, id, page, size)
	default:
		var project, caseID *uuid.UUID
		for key, target := range map[string]**uuid.UUID{"project_id": &project, "case_id": &caseID} {
			if value := r.URL.Query().Get(key); value != "" {
				parsed, e := parseUUID(value)
				if e != nil {
					apperrors.HandleError(w, e)
					return
				}
				*target = &parsed
			}
		}
		data, total, err = h.store.CaseDispatchList(r.Context(), claims.TenantID, project, caseID, page, size)
	}
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if pattern == "/api/v1/flightcase-dispatches" || pattern == "/api/v1/flightcase-dispatches/{id}/history" {
		response.SuccessWithMeta(w, data, response.Meta{Page: page, PerPage: size, Total: total})
	} else {
		response.Success(w, data)
	}
}
func (h *CaseDispatchHandler) Write(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	pattern := chi.RouteContext(r.Context()).RoutePattern()
	action := ""
	var target *uuid.UUID
	if pattern == "/api/v1/flightcase-dispatches/create-commands" {
		action = "create"
	} else {
		id, err := stockEquipmentID(r)
		if err != nil {
			apperrors.HandleError(w, err)
			return
		}
		target = &id
		if pattern == "/api/v1/flightcases/{id}/policy" {
			action = "policy"
		}
	}
	raw, err := readDispatchJSON(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if action == "" {
		var c rental.CaseDispatchCommand
		if json.Unmarshal(raw, &c) != nil {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
		action = c.Action
	}
	if !dispatchRole(claims.Role, action) {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	if err = validateDispatchJSON(action, raw); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.references.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	result, err := h.store.ExecuteCaseDispatch(r.Context(), claims.TenantID, claims.UserID, target, action, raw, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *CaseDispatchHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	op, err := parseUUID(chi.URLParam(r, "operation_id"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	raw, err := readDispatchJSON(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var c rental.CaseDispatchResolve
	if err = dispatchObject(raw, []string{"target_id", "action", "command"}, map[string]bool{"target_id": true}, &c); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if !dispatchRole(claims.Role, c.Action) {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	if err = validateDispatchJSON(c.Action, c.Command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.ResolveCaseDispatch(r.Context(), claims.TenantID, claims.UserID, op, c)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
