package httphandler

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type NotificationHandler struct {
	service    *application.NotificationService
	delivery   *application.DeliveryService
	credential []byte
	logger     zerolog.Logger
}

func NewNotificationHandler(service *application.NotificationService, logger zerolog.Logger) *NotificationHandler {
	return &NotificationHandler{
		service: service,
		logger:  logger.With().Str("handler", "notification").Logger(),
	}
}

// minCredentialLength matches the requirement of the other service credentials.
const minCredentialLength = 32

// AcceptInternalCalls lets services that know the credential create
// notifications for actions of any user. It reports whether it is usable.
func (h *NotificationHandler) AcceptInternalCalls(credential string, delivery *application.DeliveryService) bool {
	if len(credential) < minCredentialLength {
		return false
	}
	h.credential, h.delivery = []byte(credential), delivery
	return true
}

// requireSender admits admins, managers and internal calls. The tenant always
// comes from the forwarded user token.
func (h *NotificationHandler) requireSender(next http.Handler) http.Handler {
	byRole := middleware.RequireRole("admin", "manager")(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.fromService(r) {
			next.ServeHTTP(w, r)
			return
		}
		byRole.ServeHTTP(w, r)
	})
}

func (h *NotificationHandler) fromService(r *http.Request) bool {
	given := []byte(r.Header.Get("X-Service-Credential"))
	return len(h.credential) > 0 && subtle.ConstantTimeCompare(given, h.credential) == 1
}

// requireCredential admits other services only. They act without a user, for
// example when a deadline is reached, and therefore name the tenant themselves.
func (h *NotificationHandler) requireCredential(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.fromService(r) {
			errors.HandleError(w, errors.ErrUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CreateInternal stores a notification once per id: 201 for a new one, 200 when
// the same delivery was already stored or nobody wants it. Without user_id it goes
// to everyone the type is meant for.
func (h *NotificationHandler) CreateInternal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       uuid.UUID `json:"id"`
		TenantID uuid.UUID `json:"tenant_id"`
		application.CreateNotificationRequest
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Die Anfrage ist ungültig."))
		return
	}
	created, err := h.delivery.Deliver(r.Context(), req.TenantID, req.ID, req.CreateNotificationRequest)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if created {
		response.Created(w, map[string]uuid.UUID{"id": req.ID})
		return
	}
	response.Success(w, map[string]uuid.UUID{"id": req.ID})
}

func (h *NotificationHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	p := pagination.Parse(r)

	filter := domain.NotificationFilter{
		Page:    p.Page,
		PerPage: p.PerPage,
	}

	isReadParam := r.URL.Query().Get("is_read")
	if isReadParam == "true" {
		v := true
		filter.IsRead = &v
	} else if isReadParam == "false" {
		v := false
		filter.IsRead = &v
	}

	items, total, err := h.service.List(r.Context(), claims.TenantID, claims.UserID, filter)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.SuccessWithMeta(w, items, response.Meta{
		Page:    p.Page,
		PerPage: p.PerPage,
		Total:   total,
	})
}

func (h *NotificationHandler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	count, err := h.service.UnreadCount(r.Context(), claims.TenantID, claims.UserID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, domain.UnreadCount{Count: count})
}

func (h *NotificationHandler) MarkAsRead(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	if err := h.service.MarkAsRead(r.Context(), id, claims.TenantID, claims.UserID); err != nil {
		errors.HandleError(w, err)
		return
	}

	response.NoContent(w)
}

func (h *NotificationHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	count, err := h.service.MarkAllRead(r.Context(), claims.TenantID, claims.UserID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, map[string]int64{"updated": count})
}

func (h *NotificationHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.CreateNotificationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Die Anfrage ist ungültig."))
		return
	}

	created, err := h.service.Create(r.Context(), claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, created)
}
