package httphandler

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
)

// RegisterShop adds what the web shop needs. The internal routes are for the
// customer-service only; the gateway does not know them.
func (h *PhotoHandler) RegisterShop(r chi.Router, jwtMiddleware func(http.Handler) http.Handler, credential string) {
	r.With(jwtMiddleware, middleware.RequireRole("admin", "manager")).Get("/api/v1/photos/shop", func(w http.ResponseWriter, r *http.Request) {
		h.shopPhotos(w, r, middleware.GetClaims(r.Context()).TenantID)
	})
	r.Group(func(r chi.Router) {
		r.Use(servicekey.Require(credential))
		r.Get("/internal/v1/shop/photos", func(w http.ResponseWriter, r *http.Request) {
			if tenant, ok := shopTenant(w, r); ok {
				h.shopPhotos(w, r, tenant)
			}
		})
		r.Get("/internal/v1/shop/photos/{id}/{size}", h.shopImage)
	})
}

func shopTenant(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	tenant, err := uuid.Parse(r.URL.Query().Get("tenant_id"))
	if err != nil || tenant == uuid.Nil {
		errors.HandleError(w, errors.ErrBadRequest)
		return uuid.Nil, false
	}
	return tenant, true
}

// shopPhotos lists the released pictures of equipment=id,id and types=id,id.
func (h *PhotoHandler) shopPhotos(w http.ResponseWriter, r *http.Request, tenant uuid.UUID) {
	equipment, err := idList(r.URL.Query().Get("equipment"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	types, err := idList(r.URL.Query().Get("types"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	photos, err := h.photos.ShopPhotos(r.Context(), tenant, equipment, types)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, photos)
}

func (h *PhotoHandler) shopImage(w http.ResponseWriter, r *http.Request) {
	tenant, ok := shopTenant(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	size := chi.URLParam(r, "size")
	if err != nil || (size != "large" && size != "thumbnail") {
		errors.HandleError(w, errors.ErrNotFound)
		return
	}
	content, err := h.photos.ShopImage(r.Context(), tenant, id, size == "thumbnail")
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	_, _ = w.Write(content)
}
