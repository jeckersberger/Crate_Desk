package httphandler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// OrderTokenHeader opens the status page. The token never stands in an address,
// where it would end up in logs and histories.
const OrderTokenHeader = "X-Order-Token"

// maxShopBody is plenty for 50 positions and a remark.
const maxShopBody = 64 << 10

// ShopHandler serves the web shop: the public part and the one for staff.
type ShopHandler struct{ service *application.ShopService }

func NewShopHandler(service *application.ShopService) *ShopHandler {
	return &ShopHandler{service: service}
}

func shopLimit(client *redis.Client, scope string, requests int, window time.Duration, closed bool) func(http.Handler) http.Handler {
	return middleware.RateLimit(middleware.RateLimitConfig{MaxRequests: requests, Window: window, Client: client, FailClosed: closed, Scope: "shop:" + scope})
}

// RegisterPublic adds the only routes of this service that need no login.
func (h *ShopHandler) RegisterPublic(r chi.Router, client *redis.Client) {
	r.Route("/api/v1/public/shop", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Referrer-Policy", "no-referrer")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Cache-Control", "no-store")
				r.Body = http.MaxBytesReader(w, r.Body, maxShopBody)
				next.ServeHTTP(w, r)
			})
		})
		r.Group(func(r chi.Router) {
			r.Use(shopLimit(client, "catalogue", 120, time.Minute, false))
			r.Get("/", shopPublic(func(r *http.Request) (any, error) { return h.service.Info(r.Context()) }))
			r.Get("/categories", shopPublic(func(r *http.Request) (any, error) { return h.service.Categories(r.Context()) }))
			r.Get("/items", h.items)
			r.Get("/items/{kind}/{id}", shopPublic(h.item))
		})
		r.With(shopLimit(client, "photos", 600, time.Minute, false)).Get("/photos/{id}/{size}", h.photo)
		r.With(shopLimit(client, "quote", 60, time.Minute, false)).Post("/quote", shopPublic(h.quote))
		r.With(shopLimit(client, "order", 5, 10*time.Minute, true)).Post("/orders", h.order)
		r.With(shopLimit(client, "status", 60, time.Minute, false)).Get("/order", shopPublic(func(r *http.Request) (any, error) {
			return h.service.Status(r.Context(), r.Header.Get(OrderTokenHeader))
		}))
		r.With(shopLimit(client, "withdraw", 10, time.Minute, true)).Post("/order/cancel", shopPublic(func(r *http.Request) (any, error) {
			return h.service.Withdraw(r.Context(), r.Header.Get(OrderTokenHeader))
		}))
	})
}

func shopPublic(run func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := run(r)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		response.Success(w, result)
	}
}

func (h *ShopHandler) items(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := domain.ShopQuery{Search: query.Get("search"), Page: 1}
	if raw := query.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil {
			errors.HandleError(w, errors.ErrBadRequest)
			return
		}
		filter.Page = page
	}
	if raw := query.Get("category_id"); raw != "" {
		id, err := parseUUID(raw)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		filter.Category = &id
	}
	items, total, err := h.service.Items(r.Context(), filter, query.Get("start"), query.Get("end"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: max(filter.Page, 1), PerPage: application.ShopPageSize, Total: total})
}

func (h *ShopHandler) item(r *http.Request) (any, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		id = uuid.Nil // the service answers "not found" like for everything unknown
	}
	return h.service.Detail(r.Context(), domain.ShopRef{Kind: chi.URLParam(r, "kind"), ID: id})
}

func (h *ShopHandler) photo(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, errors.ErrNotFound)
		return
	}
	content, err := h.service.Image(r.Context(), id, chi.URLParam(r, "size"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	// Short enough that a picture taken out of the shop disappears soon.
	w.Header().Set("Cache-Control", "public, max-age=600")
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	_, _ = w.Write(content)
}

func shopBody(r *http.Request, target any) error {
	if json.NewDecoder(r.Body).Decode(target) != nil {
		return errors.ErrBadRequest
	}
	return nil
}

func (h *ShopHandler) quote(r *http.Request) (any, error) {
	var req struct {
		Start string            `json:"start"`
		End   string            `json:"end"`
		Lines []domain.ShopLine `json:"lines"`
		// Delivery is the place to bring everything to, absent for a pickup.
		Delivery *domain.ShopDestination `json:"delivery"`
	}
	if err := shopBody(r, &req); err != nil {
		return nil, err
	}
	return h.service.Quote(r.Context(), req.Start, req.End, req.Lines, req.Delivery)
}

func (h *ShopHandler) order(w http.ResponseWriter, r *http.Request) {
	var req application.ShopOrderRequest
	if err := shopBody(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}
	req.Language = language.From(r)
	receipt, err := h.service.Order(r.Context(), req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Created(w, receipt)
}
