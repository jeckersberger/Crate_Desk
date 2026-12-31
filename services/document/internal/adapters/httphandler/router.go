package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

// NewRouter creates and configures the chi router with all document-service routes.
func NewRouter(
	templateHandler *TemplateHandler,
	documentHandler *DocumentHandler,
	attachmentHandler *AttachmentHandler,
	photoHandler *PhotoHandler,
	renderHandler *RenderHandler,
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
	r.Use(limitBody) // 1 MB, except for file uploads
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	// Health endpoints (no auth required).
	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	// Protected routes (JWT required).
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)

		// Document template endpoints (CRUD).
		r.Route("/api/v1/document-templates", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", templateHandler.List)
			r.Get("/{id}", templateHandler.GetByID)

			// Write: admin, manager, or user
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager", "user"))
				r.Post("/", templateHandler.Create)
				r.Put("/{id}", templateHandler.Update)
			})
		})

		// Document endpoints.
		r.Route("/api/v1/documents", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", documentHandler.List)
			r.Get("/templates", templateHandler.List)
			r.Get("/{id}/download", documentHandler.Download)
			r.Get("/{id}", documentHandler.GetByID)
			r.Route("/templates/defaults", func(r chi.Router) {
				r.Get("/", renderHandler.ListDefaults)
				r.Get("/{type}/preview", renderHandler.PreviewDefault)
			})

			// Write: admin, manager, or user
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager", "user"))
				r.Post("/", documentHandler.Create)
				r.Put("/{id}", documentHandler.Update)
				r.Post("/{id}/status", documentHandler.ChangeStatus)
				r.Post("/render", renderHandler.Render)
			})
		})

		// Attachment endpoints.
		r.Route("/api/v1/attachments", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", attachmentHandler.List)
			r.Get("/{id}", attachmentHandler.GetByID)
			r.Get("/{id}/download", attachmentHandler.Download)

			// Write: admin, manager, or user
			r.With(middleware.RequireRole("admin", "manager", "user")).Post("/", attachmentHandler.Create)

			// Delete: admin or manager only
			r.With(middleware.RequireRole("admin", "manager")).Delete("/{id}", attachmentHandler.Delete)
		})

		// Photos of equipment and equipment types.
		r.Route("/api/v1/photos", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", photoHandler.List)
			r.Get("/covers", photoHandler.Covers)
			r.Get("/{id}/large", photoHandler.Large)
			r.Get("/{id}/thumbnail", photoHandler.Thumbnail)

			// Add: admin, manager, or user
			r.With(middleware.RequireRole("admin", "manager", "user")).Post("/", photoHandler.Create)

			// Change and delete: admin or manager only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Put("/order", photoHandler.Reorder)
				r.Patch("/{id}", photoHandler.Update)
				r.Delete("/{id}", photoHandler.Delete)
			})
		})
	})

	return r
}
