package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

// NewRouter creates and configures the chi router with all inventory-service routes.
func NewRouter(
	equipmentHandler *EquipmentHandler,
	categoryHandler *CategoryHandler,
	typeHandler *EquipmentTypeHandler,
	flightcaseHandler *FlightcaseHandler,
	bundleHandler *BundleHandler,
	pricingHandler *PricingHandler,
	availabilityHandler *AvailabilityHandler,
	scanResolveHandler *ScanResolveHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
	rentalHandlers ...*RentalHandler,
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

	// Protected routes (JWT required).
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)
		if len(rentalHandlers) > 0 && rentalHandlers[0] != nil {
			h := rentalHandlers[0]
			if store, ok := h.store.(CaseDispatchStore); ok {
				registerCaseDispatch(r, store, h)
			}
			if store, ok := h.store.(WarehouseBookingStore); ok {
				bookings := &WarehouseBookingHandler{store: store, references: h}
				r.Post("/api/v1/equipment/{id}/warehouse-commands", bookings.Command)
				r.Get("/api/v1/equipment/{id}/warehouse-history", bookings.History)
				r.Post("/api/v1/equipment/{id}/warehouse-operations/{operation_id}/resolve", bookings.Resolve)
			}
			if store, ok := h.store.(FlightcaseStore); ok {
				registerFlightcaseAuthority(r, store)
			}
			if store, ok := h.store.(TransferStore); ok {
				transfers := &TransferHandler{store: store, references: h}
				r.Get("/api/v1/stock-transfers", transfers.List)
				r.Post("/api/v1/stock-transfers", transfers.Create)
				r.Get("/api/v1/stock-transfers/{id}", transfers.Detail)
				r.Get("/api/v1/stock-transfers/{id}/history", transfers.History)
				r.Post("/api/v1/stock-transfers/{id}/commands", transfers.Command)
			}
			if store, ok := h.store.(CountStore); ok {
				counts := &CountHandler{store: store, references: h}
				r.Get("/api/v1/stock-counts", counts.List)
				r.Post("/api/v1/stock-counts", counts.Create)
				r.Get("/api/v1/stock-counts/{id}", counts.Detail)
				r.Post("/api/v1/stock-counts/{id}/commands", counts.Command)
				r.Post("/api/v1/stock-counts/operations/{operation_id}/resolve", counts.Resolve)
			}
			if store, ok := h.store.(StockListStore); ok {
				registerStockList(r, store, h)
			}
			if store, ok := h.store.(LocationStore); ok {
				locations := &LocationHandler{store: store, references: h}
				r.Post("/api/v1/equipment/{id}/location-commands", locations.Command)
				r.Get("/api/v1/equipment/{id}/location-history", locations.History)
			}
			if store, ok := h.store.(MasterdataStore); ok {
				masterdata := NewMasterdataHandler(store)
				r.Post("/api/v1/equipment/create-commands", masterdata.CreateEquipment)
				r.Post("/api/v1/equipment/{id}/metadata-commands", masterdata.EquipmentMetadata)
				r.Post("/api/v1/equipment-types/create-commands", masterdata.CreateType)
				r.Post("/api/v1/equipment-types/{id}/item-commands", masterdata.AddTypeItems)
				r.Post("/api/v1/equipment-types/{id}/metadata-commands", masterdata.TypeMetadata)
			}
			if store, ok := h.store.(RFIDStore); ok {
				rfid := NewRFIDHandler(store)
				r.Get("/api/v1/equipment/{id}/rfid", rfid.Get)
				r.Post("/api/v1/equipment/{id}/rfid-commands", rfid.Command)
			}
			if store, ok := h.store.(HoldStore); ok {
				registerHolds(r, store)
			}
			if store, ok := h.store.(ConditionStore); ok {
				registerCondition(r, store)
			}
			if store, ok := h.store.(AccessoryStore); ok {
				registerAccessories(r, store)
			}
			if store, ok := h.store.(ReportStore); ok {
				registerReports(r, store)
			}
			if store, ok := h.store.(StockStore); ok {
				stock := NewStockHandler(store)
				r.Get("/api/v1/equipment/{id}/stock", stock.Get)
				r.Get("/api/v1/equipment/{id}/stock-history", stock.History)
				r.Post("/api/v1/equipment/{id}/stock-commands", stock.Command)
			}
			r.Post("/api/v1/rental/packing-commands", h.PackingCommand)
			r.Post("/api/v1/rental/packing-lifecycle-commands", h.PackingLifecycleCommand)
			r.Get("/api/v1/rental/packing", h.Packing)
			r.Post("/api/v1/rental/commands", h.Command)
			r.Post("/api/v1/rental/project-commands", h.ProjectCommand)
			r.Post("/api/v1/rental/requirement-commands", h.RequirementCommand)
			r.Get("/api/v1/rental/requirements", h.Requirements)
			r.Post("/api/v1/rental/period-commands", h.PeriodCommand)
			r.Get("/api/v1/rental/projects/{id}/equipment", h.ProjectEquipment)
			r.Get("/api/v1/rental/projects/{id}/late-returns", h.LateReturns)
			r.Get("/api/v1/rental/equipment/{id}/allocations", h.EquipmentAllocations)
		}

		// Equipment endpoints.
		r.Route("/api/v1/equipment", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", equipmentHandler.List)
			r.Get("/search", equipmentHandler.Search)
			r.Get("/availability", availabilityHandler.ListAvailability)
			r.Get("/shortages", availabilityHandler.ListShortages)
			r.Get("/lookup/barcode/{barcode}", equipmentHandler.LookupBarcode)
			r.Get("/lookup/rfid/{tag}", equipmentHandler.LookupRFID)
			r.Get("/{id}", equipmentHandler.Get)
			r.Get("/{id}/history", equipmentHandler.GetHistory)
			r.Get("/{id}/availability", availabilityHandler.GetItemAvailability)
			r.Post("/match-codes", equipmentHandler.MatchCodes)
			r.Post("/availability-check", availabilityHandler.CheckSingle)
			r.Post("/batch-availability", availabilityHandler.CheckBatch)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", legacyMasterdataConflict)
				r.Put("/{id}", legacyMasterdataConflict)
				r.Patch("/{id}/status", equipmentHandler.UpdateStatus)
				r.Patch("/{id}/condition", equipmentHandler.UpdateCondition)
				r.Patch("/{id}/rfid", equipmentHandler.AssignRFID)
				r.Post("/{id}/calculate-price", pricingHandler.CalculatePrice)
			})

			// Delete: admin only
			r.With(middleware.RequireRole("admin")).Delete("/{id}", equipmentHandler.Delete)
		})

		// Category endpoints.
		r.Route("/api/v1/categories", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", categoryHandler.List)
			r.Get("/{id}", categoryHandler.Get)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", categoryHandler.Create)
				r.Put("/{id}", categoryHandler.Update)
			})

			// Delete: admin only
			r.With(middleware.RequireRole("admin")).Delete("/{id}", categoryHandler.Delete)
		})

		// Equipment type endpoints.
		r.Route("/api/v1/equipment-types", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", typeHandler.List)
			r.Get("/{id}", typeHandler.Get)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", legacyMasterdataConflict)
				r.Put("/{id}", legacyMasterdataConflict)
				r.Post("/{id}/create-items", legacyMasterdataConflict)
			})

			// Delete: admin only
			r.With(middleware.RequireRole("admin")).Delete("/{id}", legacyMasterdataConflict)
		})

		// Price rule endpoints.
		r.Route("/api/v1/price-rules", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", pricingHandler.ListPriceRules)
			r.Get("/factors", pricingHandler.GetFactors)
			r.Get("/settings", pricingHandler.GetSettings)
			r.Post("/calculate", pricingHandler.CalculateBatch)
			r.Post("/preview", pricingHandler.Preview)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", pricingHandler.CreatePriceRule)
				r.Put("/{id}", pricingHandler.UpdatePriceRule)
				r.Delete("/{id}", pricingHandler.DeletePriceRule)
				r.Put("/factors", pricingHandler.PutFactors)
				r.Put("/settings", pricingHandler.PutSettings)
			})
		})

		// Scan resolve endpoint (used by scanner-service).
		r.Route("/api/v1/scan", func(r chi.Router) {
			r.Get("/resolve/{identifier}", scanResolveHandler.Resolve)
		})

		// Flightcase endpoints.
		r.Route("/api/v1/flightcases", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", flightcaseHandler.List)
			r.Get("/{id}", flightcaseHandler.Get)
			r.Get("/{id}/items", flightcaseHandler.GetItems)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", flightcaseHandler.Create)
				r.Put("/{id}", flightcaseHandler.Update)
				r.Post("/{id}/items", flightcaseHandler.AddItem)
			})

			// Delete: admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin"))
				r.Delete("/{id}", flightcaseHandler.Delete)
				r.Delete("/{id}/items/{itemId}", flightcaseHandler.RemoveItem)
			})
		})

		// Equipment bundle endpoints.
		r.Route("/api/v1/equipment-bundles", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", bundleHandler.List)
			r.Get("/{id}", bundleHandler.Get)

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", bundleHandler.Create)
				r.Put("/{id}", bundleHandler.Update)
				r.Post("/{id}/items", bundleHandler.AddItem)
			})

			// Delete: admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin"))
				r.Delete("/{id}", bundleHandler.Delete)
				r.Delete("/{id}/items/{itemId}", bundleHandler.RemoveItem)
			})
		})
	})

	return r
}
