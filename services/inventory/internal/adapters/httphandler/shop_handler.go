package httphandler

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const (
	maxShopSearch = 100
	maxShopPage   = 10_000
)

// ShopHandler serves the offer of the web shop: to staff, and to the
// customer-service, which answers the public. The gateway does not know the
// internal routes.
type ShopHandler struct{ service *application.ShopService }

func NewShopHandler(service *application.ShopService) *ShopHandler {
	return &ShopHandler{service: service}
}

// Register adds the routes; credential is shared with the other services.
func (h *ShopHandler) Register(r chi.Router, jwtMiddleware func(http.Handler) http.Handler, credential string) {
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware, middleware.RequireRole("admin", "manager"))
		r.Get("/api/v1/equipment-shop", h.Overview)
		r.Post("/api/v1/equipment-shop/changes", h.Change)
		r.Post("/api/v1/equipment-articles/quote", h.QuoteArticles)
	})
	r.Group(func(r chi.Router) {
		r.Use(servicekey.Require(credential))
		r.Get("/internal/v1/shop/categories", h.Categories)
		r.Get("/internal/v1/shop/items", h.Items)
		r.Get("/internal/v1/shop/items/{kind}/{id}", h.Detail)
		r.Post("/internal/v1/shop/quote", h.Quote)
	})
}

func shopFilter(r *http.Request) (domain.ShopFilter, error) {
	query, page := r.URL.Query(), pagination.Parse(r)
	filter := domain.ShopFilter{Search: strings.TrimSpace(query.Get("search")), Kind: query.Get("kind"), Page: min(page.Page, maxShopPage), PerPage: page.PerPage}
	if utf8.RuneCountInString(filter.Search) > maxShopSearch || !utf8.ValidString(filter.Search) || strings.ContainsRune(filter.Search, 0) {
		return filter, apperrors.Wrap(apperrors.ErrBadRequest, "Der Suchtext darf höchstens 100 Zeichen lang sein.")
	}
	if filter.Kind != "" && filter.Kind != domain.ShopDevice && filter.Kind != domain.ShopType && filter.Kind != domain.ShopSet {
		return filter, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte nach Geräten, Gerätetypen oder Sets filtern.")
	}
	if raw := query.Get("category_id"); raw != "" {
		id, err := parseUUID(raw)
		if err != nil {
			return filter, err
		}
		filter.Category = &id
	}
	return filter, nil
}

func shopTenant(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.URL.Query().Get("tenant_id"))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apperrors.ErrBadRequest
	}
	return id, nil
}

func shopPage[T any](w http.ResponseWriter, filter domain.ShopFilter, items []T, total int64, err error) {
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: filter.Page, PerPage: filter.PerPage, Total: total})
}

// Overview lists for staff what can be offered and what is.
func (h *ShopHandler) Overview(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	filter, err := shopFilter(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	switch raw := r.URL.Query().Get("visible"); raw {
	case "":
	case "true", "false":
		visible := raw == "true"
		filter.Visible = &visible
	default:
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	items, total, err := h.service.Overview(r.Context(), claims.TenantID, filter)
	shopPage(w, filter, items, total, err)
}

// Change switches items on or off or saves the text of one.
func (h *ShopHandler) Change(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var change domain.ShopChange
	if err := decodeMasterdata(r, &change); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if err := h.service.Change(r.Context(), claims.TenantID, claims.UserID, change); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.NoContent(w)
}

func (h *ShopHandler) Categories(w http.ResponseWriter, r *http.Request) {
	tenant, err := shopTenant(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	categories, err := h.service.Categories(r.Context(), tenant)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, categories)
}

func (h *ShopHandler) Items(w http.ResponseWriter, r *http.Request) {
	tenant, err := shopTenant(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	filter, err := shopFilter(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	items, total, err := h.service.PublicItems(r.Context(), tenant, filter)
	shopPage(w, filter, items, total, err)
}

func (h *ShopHandler) Detail(w http.ResponseWriter, r *http.Request) {
	tenant, err := shopTenant(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	id, _ := uuid.Parse(chi.URLParam(r, "id"))
	ref := domain.ShopRef{Kind: chi.URLParam(r, "kind"), ID: id}
	if !ref.Valid() {
		apperrors.HandleError(w, apperrors.ErrNotFound)
		return
	}
	detail, err := h.service.Detail(r.Context(), tenant, ref)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, detail)
}

// QuoteArticles prices, checks and allocates devices, types and sets for staff.
// It works for every article, whether or not it is in the web shop.
func (h *ShopHandler) QuoteArticles(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var req application.ShopQuoteRequest
	if err := decodeMasterdata(r, &req); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	req.TenantID, req.Accepted = claims.TenantID, true
	quote, err := h.service.Quote(r.Context(), req)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, quote)
}

func (h *ShopHandler) Quote(w http.ResponseWriter, r *http.Request) {
	var req application.ShopQuoteRequest
	if err := decodeMasterdata(r, &req); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	quote, err := h.service.Quote(r.Context(), req)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, quote)
}
