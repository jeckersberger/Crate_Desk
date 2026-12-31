package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

func NewRouter(
	scheduleHandler *ScheduleHandler,
	taskHandler *TaskHandler,
	echeckHandler *ECheckHandler,
	dashboardHandler *DashboardHandler,
	holdHandler *HoldHandler,
	logger zerolog.Logger,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
) *chi.Mux {
	r := chi.NewRouter()
	handle := func(next handlerFunc) http.HandlerFunc { return authenticated(logger, next) }

	r.Use(recoveryMiddleware)
	r.Use(middleware.MaxBodySize(1 << 20)) // 1 MB body limit
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)

		r.Route("/api/v1/maintenance-schedules", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", handle(scheduleHandler.List))
			r.Get("/{id}", handle(scheduleHandler.Get))

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", handle(scheduleHandler.Create))
				r.Put("/{id}", handle(scheduleHandler.Update))
			})
		})

		r.Route("/api/v1/maintenance-tasks", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", handle(taskHandler.List))
			r.With(middleware.RequireRole("admin", "manager")).Get("/report", handle(taskHandler.RepairCosts))
			r.Get("/{id}", handle(taskHandler.Get))
			r.Get("/{id}/logs", handle(taskHandler.ListLogs))

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", handle(taskHandler.Create))
				r.Put("/{id}", handle(taskHandler.Update))
				r.Patch("/{id}/complete", handle(taskHandler.Complete))
			})

			// Delete: admin only
			r.With(middleware.RequireRole("admin")).Delete("/{id}", handle(taskHandler.Delete))
		})

		r.Get("/api/v1/maintenance/dashboard", handle(dashboardHandler.Get))

		r.Route("/api/v1/maintenance/holds", func(r chi.Router) {
			r.Get("/", handle(holdHandler.List))
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Put("/{id}", handle(holdHandler.Set))
				r.Delete("/{id}", handle(holdHandler.Release))
			})
		})

		r.Route("/api/v1/maintenance/echeck", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", handle(echeckHandler.List))
			r.Get("/limits", handle(echeckHandler.Limits))
			r.Get("/overdue", handle(echeckHandler.ListOverdue))
			r.Get("/{equipmentId}", handle(echeckHandler.ListByEquipment))

			// Write: manager or admin only
			r.With(middleware.RequireRole("admin", "manager")).Post("/", handle(echeckHandler.Create))
			r.With(middleware.RequireRole("admin", "manager")).Post("/import", handle(echeckHandler.Import))
		})
	})

	return r
}
