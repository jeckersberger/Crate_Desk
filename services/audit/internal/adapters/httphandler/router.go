package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

func NewRouter(
	auditLogHandler *AuditLogHandler,
	auditPolicyHandler *AuditPolicyHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
) *chi.Mux {
	r := chi.NewRouter()

	r.Use(recoveryMiddleware)
	r.Use(middleware.MaxBodySize(1 << 20)) // 1 MB body limit
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)

		// Reported by the other services inside the Docker network; not routed by the gateway.
		r.Post("/internal/v1/audit-events", auditLogHandler.Append)

		// The log shows what every user did, so only admin and manager may read it.
		r.Route("/api/v1/audit-logs", func(r chi.Router) {
			r.Use(middleware.RequireRole("admin", "manager"))
			r.Get("/", auditLogHandler.List)
			r.Get("/verify", auditLogHandler.Verify)
			r.Get("/export", auditLogHandler.Export)
			r.Get("/{id}", auditLogHandler.Get)
		})

		r.Route("/api/v1/audit-policies", func(r chi.Router) {
			r.Use(middleware.RequireRole("admin", "manager"))
			r.Get("/", auditPolicyHandler.List)
		})
	})

	return r
}
