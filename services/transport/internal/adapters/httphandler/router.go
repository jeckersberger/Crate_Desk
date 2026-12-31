package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
)

// NewRouter creates and configures the chi router with all transport-service routes.
func NewRouter(
	vehicleHandler *VehicleHandler,
	orderHandler *OrderHandler,
	routeHandler *RouteHandler,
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

	// Only for the web shop of this installation; the proxy does not forward the path.
	r.With(servicekey.Require(routeHandler.credential)).Post("/internal/v1/shop/distance", routeHandler.Distance)

	// Protected routes (JWT required).
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)

		// Vehicle endpoints.
		r.Route("/api/v1/vehicles", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", vehicleHandler.List)
			r.Get("/{id}", vehicleHandler.GetByID)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", vehicleHandler.Create)
				r.Put("/{id}", vehicleHandler.Update)
				r.Patch("/{id}/status", vehicleHandler.ChangeStatus)
			})

			// Delete: admin only
			r.With(middleware.RequireRole("admin")).Delete("/{id}", vehicleHandler.Delete)
		})

		// Transport order endpoints.
		r.Route("/api/v1/transport-orders", func(r chi.Router) {
			// Read: all authenticated users. The capacity check only calculates.
			r.Get("/", orderHandler.List)
			r.Get("/summary", orderHandler.Summary)
			r.Get("/route-settings", routeHandler.Settings)
			r.Get("/{id}", orderHandler.getByID())
			r.Get("/{id}/items", orderHandler.listItems())
			r.Get("/{id}/costs", orderHandler.listCosts())
			r.Get("/{id}/events", orderHandler.listEvents())
			r.Get("/{id}/delivery-proof", orderHandler.getDeliveryProof())
			r.Post("/{id}/capacity-check", orderHandler.capacityCheck())

			// Running a tour: the service limits the role "user" to its own tours.
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager", "user"))
				r.Patch("/{id}/status", orderHandler.changeStatus())
				r.Patch("/{id}/complete", orderHandler.complete())
				r.Patch("/{id}/mileage", orderHandler.correctMileage())
				r.Post("/{id}/delivery-proof", orderHandler.recordDelivery())
				r.Post("/{id}/events", orderHandler.addNote())
			})

			// Planning, load and costs: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", orderHandler.Create)
				r.Post("/route", routeHandler.Plan)
				r.Put("/{id}", orderHandler.update())
				r.Patch("/{id}/pricing", orderHandler.setPricing())
				r.Post("/{id}/items", orderHandler.addItem())
				r.Post("/{id}/items/import", orderHandler.importItems())
				r.Put("/{id}/items/{itemId}", orderHandler.updateItem())
				r.Delete("/{id}/items/{itemId}", orderHandler.removeItem())
				r.Post("/{id}/costs", orderHandler.addCost())
				r.Delete("/{id}/costs/{costId}", orderHandler.removeCost())
			})

			// Access to the route service: admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin"))
				r.Put("/route-settings", routeHandler.SaveKey)
				r.Delete("/route-settings", routeHandler.RemoveKey)
			})
		})
	})

	return r
}
