package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

// NewRouter creates and configures the chi router with all federation-service routes.
func NewRouter(
	partnerHandler *PartnerHandler,
	loans *LoanHandler,
	requestHandler *RequestHandler,
	connectionHandler *ConnectionHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
) *chi.Mux {
	r := chi.NewRouter()

	// Global middleware (order matters: outermost first).
	r.Use(recoveryMiddleware)
	r.Use(middleware.MaxBodySize(1 << 20)) // 1 MB body limit
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	// Health endpoints (no auth required).
	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	// Partner installations prove themselves by signatures instead of a JWT.
	connectionHandler.link.Routes(r)

	// Protected routes (JWT required).
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)

		// Federation partners.
		r.Route("/api/v1/federation-partners", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", partnerHandler.List)
			r.Get("/{id}", partnerHandler.Get)

			// Write: admin or manager
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", partnerHandler.Create)
				r.Put("/{id}", partnerHandler.Update)
			})
		})

		connectionHandler.Routes(r)

		loans.Routes(r)

		// Sub-rentals from partner companies.
		r.Route("/api/v1/federation-requests", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", requestHandler.List)
			r.Get("/{id}", requestHandler.Get)

			// Write: admin or manager
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", requestHandler.Create)
				r.Put("/{id}", requestHandler.Update)
				r.Patch("/{id}/status", requestHandler.ChangeStatus)
			})
		})
	})

	return r
}
