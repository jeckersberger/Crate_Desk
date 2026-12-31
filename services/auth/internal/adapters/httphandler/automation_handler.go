package httphandler

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	app "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// AutomationHandler antwortet nur dem Benachrichtigungsdienst: Die Pfade kennt das
// Gateway nicht, und es gilt derselbe Dienstschlüssel wie für den Mailversand.
type AutomationHandler struct {
	service    *application.AutomationService
	credential string
}

func NewAutomationHandler(service *application.AutomationService, credential string) *AutomationHandler {
	return &AutomationHandler{service: service, credential: credential}
}

func (h *AutomationHandler) routes(r chi.Router) {
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if len(h.credential) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Service-Credential")), []byte(h.credential)) != 1 {
				app.HandleError(w, app.ErrUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/tenants/{tenantID}/recipients", h.Recipients)
	r.Post("/read-tokens", h.ReadTokens)
}

func (h *AutomationHandler) Recipients(w http.ResponseWriter, r *http.Request) {
	tenant, err := uuid.Parse(chi.URLParam(r, "tenantID"))
	if err != nil {
		app.HandleError(w, app.ErrBadRequest)
		return
	}
	users, err := h.service.Recipients(r.Context(), tenant, strings.Split(r.URL.Query().Get("roles"), ","))
	if err != nil {
		app.HandleError(w, err)
		return
	}
	response.Success(w, users)
}

func (h *AutomationHandler) ReadTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := h.service.ReadTokens(r.Context())
	if err != nil {
		app.HandleError(w, err)
		return
	}
	response.Success(w, tokens)
}
