package httphandler

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// StaffRoutes: orders carry prices, so they are for admin and manager; the
// settings can only be changed by an admin.
func (h *ShopHandler) StaffRoutes(r chi.Router) {
	r.Route("/api/v1/shop", func(r chi.Router) {
		r.Use(middleware.RequireRole("admin", "manager"), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				next.ServeHTTP(w, r)
			})
		})
		r.Get("/settings", shopStaff(func(c shopCall) (any, error) { return h.service.Setup(c.Context(), c.tenant) }))
		r.With(middleware.RequireRole("admin")).Put("/settings", shopStaff(func(c shopCall) (any, error) {
			var settings domain.ShopSettings
			if err := shopBody(c.Request, &settings); err != nil {
				return nil, err
			}
			return h.service.SaveSetup(c.Context(), c.tenant, c.user, settings)
		}))
		r.Get("/orders", h.orders)
		r.Get("/orders/{id}", shopStaff(func(c shopCall) (any, error) { return h.service.OrderDetail(c.Context(), c.tenant, c.id) }))
		r.Put("/orders/{id}/note", shopStaff(func(c shopCall) (any, error) {
			var req struct {
				Note string `json:"note"`
			}
			if err := shopBody(c.Request, &req); err != nil {
				return nil, err
			}
			return map[string]bool{"saved": true}, h.service.SaveNote(c.Context(), c.tenant, c.id, req.Note)
		}))
		r.Post("/orders/{id}/reject", shopStaff(func(c shopCall) (any, error) {
			var req struct {
				Message string `json:"message"`
			}
			if err := shopBody(c.Request, &req); err != nil {
				return nil, err
			}
			return h.service.Reject(c.Context(), c.tenant, c.id, c.user, req.Message)
		}))
		r.Post("/orders/{id}/accept", h.accept)
	})
}

type shopCall struct {
	*http.Request
	tenant, user, id uuid.UUID
}

func shopStaff(run func(shopCall) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r.Context())
		if claims == nil {
			errors.HandleError(w, errors.ErrUnauthorized)
			return
		}
		call := shopCall{Request: r, tenant: claims.TenantID, user: claims.UserID}
		if raw := chi.URLParam(r, "id"); raw != "" {
			id, err := parseUUID(raw)
			if err != nil {
				errors.HandleError(w, err)
				return
			}
			call.id = id
		}
		result, err := run(call)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		response.Success(w, result)
	}
}

func (h *ShopHandler) orders(w http.ResponseWriter, r *http.Request) {
	page := pagination.Parse(r)
	filter := domain.ShopOrderFilter{Group: r.URL.Query().Get("status"), Page: page.Page, PerPage: page.PerPage}
	orders, total, err := h.service.Orders(r.Context(), middleware.GetClaims(r.Context()).TenantID, filter)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, orders, response.Meta{Page: filter.Page, PerPage: filter.PerPage, Total: total})
}

func (h *ShopHandler) accept(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(application.ShopAcceptBudget + 5*time.Second))
	shopStaff(func(c shopCall) (any, error) {
		var req application.ShopAcceptRequest
		if err := shopBody(c.Request, &req); err != nil {
			return nil, err
		}
		return h.service.Accept(c.Context(), c.tenant, c.id, c.user, r.Header.Get("Authorization"), req)
	})(w, r)
}
