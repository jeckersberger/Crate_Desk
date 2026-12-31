package httphandler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// HoldStore keeps the rental holds of the workshop.
type HoldStore interface {
	Holds(ctx context.Context, tenant, equipment uuid.UUID, released bool) ([]domain.EquipmentHold, error)
	HoldHistory(ctx context.Context, tenant, equipment uuid.UUID, page, perPage int) ([]domain.HoldEvent, int64, error)
	SetHold(ctx context.Context, tenant, actor, equipment, reference uuid.UUID, wanted domain.HoldRequest) (*domain.EquipmentHold, error)
	ReleaseHold(ctx context.Context, tenant, actor, equipment, reference uuid.UUID) (*domain.EquipmentHold, error)
	OpenDamages(ctx context.Context, tenant uuid.UUID) ([]domain.OpenDamage, error)
}

// HoldHandler exposes holds per equipment and reference.
type HoldHandler struct{ store HoldStore }

func registerHolds(r chi.Router, store HoldStore) {
	h := &HoldHandler{store: store}
	r.Get("/api/v1/equipment/damages", h.Damages)
	r.Get("/api/v1/equipment/{id}/holds", h.List)
	r.Get("/api/v1/equipment/{id}/holds/history", h.History)
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireRole("admin", "manager"))
		r.Put("/api/v1/equipment/{id}/holds/{reference_id}", h.Set)
		r.Delete("/api/v1/equipment/{id}/holds/{reference_id}", h.Release)
	})
}

// Damages returns reported damage that nobody has turned into a workshop task yet.
func (h *HoldHandler) Damages(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	result, err := h.store.OpenDamages(r.Context(), claims.TenantID)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

// List returns the active holds; ?include_released=true adds the released ones.
func (h *HoldHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.Holds(r.Context(), claims.TenantID, id, r.URL.Query().Get("include_released") == "true")
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

// History returns who set, changed or released holds, newest first.
func (h *HoldHandler) History(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	p := pagination.Parse(r)
	events, total, err := h.store.HoldHistory(r.Context(), claims.TenantID, id, p.Page, p.PerPage)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, events, response.Meta{Page: p.Page, PerPage: p.PerPage, Total: total})
}

func (h *HoldHandler) Set(w http.ResponseWriter, r *http.Request) {
	var wanted domain.HoldRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wanted); err != nil || decoder.Decode(new(any)) != io.EOF {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	h.change(w, r, func(tenant, actor, equipment, reference uuid.UUID) (*domain.EquipmentHold, error) {
		return h.store.SetHold(r.Context(), tenant, actor, equipment, reference, wanted)
	})
}

func (h *HoldHandler) Release(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, func(tenant, actor, equipment, reference uuid.UUID) (*domain.EquipmentHold, error) {
		return h.store.ReleaseHold(r.Context(), tenant, actor, equipment, reference)
	})
}

func (h *HoldHandler) change(w http.ResponseWriter, r *http.Request, apply func(tenant, actor, equipment, reference uuid.UUID) (*domain.EquipmentHold, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	equipment, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	reference, err := uuid.Parse(chi.URLParam(r, "reference_id"))
	if err != nil || reference == uuid.Nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	result, err := apply(claims.TenantID, claims.UserID, equipment, reference)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
