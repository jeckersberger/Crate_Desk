package httphandler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// AccessoryStore keeps which items go along with an item.
type AccessoryStore interface {
	Accessories(ctx context.Context, tenant, equipment uuid.UUID) ([]domain.Accessory, error)
	OfferedAccessories(ctx context.Context, tenant, equipment uuid.UUID) ([]domain.Accessory, error)
	SetAccessory(ctx context.Context, tenant, actor, equipment, accessory uuid.UUID, wanted domain.AccessoryRequest) error
	RemoveAccessory(ctx context.Context, tenant, actor, equipment, accessory uuid.UUID) error
}

// AccessoryHandler exposes the accessories of an item.
type AccessoryHandler struct{ store AccessoryStore }

func registerAccessories(r chi.Router, store AccessoryStore) {
	h := &AccessoryHandler{store: store}
	r.Get("/api/v1/equipment/{id}/accessories", h.list(store.Accessories))
	r.Get("/api/v1/equipment/{id}/accessories/offer", h.list(store.OfferedAccessories))
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireRole("admin", "manager"))
		r.Put("/api/v1/equipment/{id}/accessories/{accessory_id}", h.Set)
		r.Delete("/api/v1/equipment/{id}/accessories/{accessory_id}", h.Remove)
	})
}

// list answers with the direct accessories or with everything to be offered
// when one piece of the item is assigned to a project.
func (h *AccessoryHandler) list(read func(ctx context.Context, tenant, equipment uuid.UUID) ([]domain.Accessory, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		result, err := read(r.Context(), claims.TenantID, id)
		if err != nil {
			apperrors.HandleError(w, err)
			return
		}
		response.Success(w, result)
	}
}

// Set adds or changes one accessory and answers with the new list.
func (h *AccessoryHandler) Set(w http.ResponseWriter, r *http.Request) {
	var wanted domain.AccessoryRequest
	if err := decodeMasterdata(r, &wanted); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	h.change(w, r, func(tenant, actor, equipment, accessory uuid.UUID) error {
		return h.store.SetAccessory(r.Context(), tenant, actor, equipment, accessory, wanted)
	})
}

// Remove ends one link and answers with the new list.
func (h *AccessoryHandler) Remove(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, func(tenant, actor, equipment, accessory uuid.UUID) error {
		return h.store.RemoveAccessory(r.Context(), tenant, actor, equipment, accessory)
	})
}

func (h *AccessoryHandler) change(w http.ResponseWriter, r *http.Request, apply func(tenant, actor, equipment, accessory uuid.UUID) error) {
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
	accessory, err := uuid.Parse(chi.URLParam(r, "accessory_id"))
	if err != nil || accessory == uuid.Nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	if err := apply(claims.TenantID, claims.UserID, equipment, accessory); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	h.list(h.store.Accessories)(w, r)
}
