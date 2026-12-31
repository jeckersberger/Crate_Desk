package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

func NewRouter(
	projectHandler *ProjectHandler,
	packlistHandler *PacklistHandler,
	reservationHandler *ReservationHandler,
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
	r.Use(middleware.MaxBodySize(1 << 20)) // 1 MB body limit
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)
		for _, register := range modules {
			register(r)
		}

		// Project endpoints
		r.Route("/api/v1/projects", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", projectHandler.List)
			r.Get("/search", projectHandler.Search)
			r.Get("/calendar", projectHandler.GetCalendar)
			r.Get("/calendar.ics", projectHandler.ExportICS)
			r.Get("/{id}", projectHandler.Get)
			r.Get("/{id}/equipment", projectHandler.ListEquipment)
			r.Get("/{id}/packlists", packlistHandler.ListByProject)
			r.Get("/{id}/checklist", projectHandler.GetChecklist)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", projectHandler.Create)
				r.Post("/from-quote", projectHandler.CreateFromQuote)
				r.Post("/{id}/copy", projectHandler.Copy)
				r.Put("/{id}", projectHandler.Update)
				r.Put("/{id}/checklist", projectHandler.SaveChecklist)
				r.Patch("/{id}/status", projectHandler.UpdateStatus)
			})

			// Warehouse staff may take unplanned devices along; the inventory service
			// makes sure that they cannot reduce or move what is planned.
			r.With(middleware.RequireRole("admin", "manager", "user")).Post("/{id}/equipment", projectHandler.AddEquipment)

			// Delete: admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin"))
				r.Delete("/{id}", projectHandler.Delete)
				r.Delete("/{id}/equipment/{equipmentId}", projectHandler.RemoveEquipment)
			})
		})

		// Packlist endpoints
		r.Route("/api/v1/packlists", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", packlistHandler.List)
			r.Get("/{id}", packlistHandler.Get)
			r.Get("/{id}/summary", packlistHandler.GetSummary)
			r.Get("/{id}/items", packlistHandler.GetItems)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", packlistHandler.Create)
				r.Patch("/{id}/status", packlistHandler.UpdateStatus)
				r.Post("/{id}/items", packlistHandler.AddItem)
				r.Post("/{id}/items/{itemId}/reconcile", packlistHandler.ReconcileItem)
				r.Post("/{id}/items/{itemId}/movements", packlistHandler.MoveItem)
				r.Delete("/{id}/items/{itemId}", packlistHandler.RemoveItem)
				r.Post("/{id}/bulk-status", packlistHandler.BulkUpdateItemStatus)
				r.Patch("/{id}/items/{itemId}/packed", packlistHandler.UpdateItemPacked)
				r.Patch("/{id}/items/{itemId}/returned", packlistHandler.UpdateItemReturned)
				r.Patch("/{id}/items/{itemId}/status", packlistHandler.UpdateItemStatus)
			})
		})

		// Reservation endpoints
		r.Route("/api/v1/reservations", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", reservationHandler.List)
			r.Get("/{id}", reservationHandler.Get)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", reservationHandler.Create)
				r.Patch("/{id}/status", reservationHandler.UpdateStatus)
				r.Patch("/{id}/period", reservationHandler.UpdatePeriod)
				r.Delete("/{id}", reservationHandler.Cancel)
			})
		})
	})

	return r
}
