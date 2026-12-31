package httphandler

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

func NewRouter(
	notificationHandler *NotificationHandler,
	preferenceHandler *PreferenceHandler,
	emailHandler *EmailHandler,
	wsHandler *WSHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
	modules ...func(chi.Router),
) *chi.Mux {
	r := chi.NewRouter()

	r.Use(recoveryMiddleware)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := int64(1 << 20)
			// 10 MiB decoded attachments + base64 overhead + bounded message text.
			if r.Method == http.MethodPost && (r.URL.Path == "/api/v1/email/send" || r.URL.Path == "/api/v1/mail/send") ||
				r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/mail/drafts/") {
				limit = 18 << 20
			}
			middleware.MaxBodySize(limit)(next).ServeHTTP(w, r)
		})
	})
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	// Only for other CrateDesk services: not routed by the gateway and only with the credential.
	r.With(notificationHandler.requireCredential).Post("/internal/v1/notifications", notificationHandler.CreateInternal)
	r.With(notificationHandler.requireCredential).Post("/internal/v1/email", emailHandler.SendInternal)

	r.Group(func(r chi.Router) {
		r.Use(websocketToken)
		r.Use(jwtMiddleware)

		for _, mount := range modules {
			mount(r)
		}

		r.Route("/api/v1/notifications", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", notificationHandler.List)
			r.Get("/unread-count", notificationHandler.UnreadCount)
			r.Get("/ws", wsHandler.ServeWS)

			// Writing to other users: admin, manager or another CrateDesk service.
			r.With(notificationHandler.requireSender).Post("/", notificationHandler.Create)

			// Own notifications: everyone, also read-only users.
			r.Group(func(r chi.Router) {
				r.Patch("/{id}/read", notificationHandler.MarkAsRead)
				r.Post("/mark-all-read", notificationHandler.MarkAllRead)
			})
		})

		r.Route("/api/v1/notification-preferences", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", preferenceHandler.List)

			// Eigene Einstellungen ändert jeder, auch wer sonst nur liest.
			r.Put("/", preferenceHandler.Update)

			r.Route("/company", func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Get("/", preferenceHandler.ListCompany)
				r.Put("/", preferenceHandler.UpdateCompany)
			})
		})

		r.Route("/api/v1/email", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/status", emailHandler.Status)

			// Write: admin, manager, or user
			r.With(middleware.RequireRole("admin", "manager")).Post("/send", emailHandler.Send)
		})
	})

	return r
}
