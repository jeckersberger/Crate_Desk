package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

// reportRoutes sind die Finanzdaten für Auswertungen, nur für Leitung und Verwaltung.
func (h *InvoiceHandler) reportRoutes(r chi.Router) {
	r.Use(middleware.RequireRole("admin", "manager"))
	r.Get("/customers", h.report(func(c call) (any, error) {
		return h.service.CustomerReport(c.Context(), c.tenantID, c.URL.Query().Get("from"), c.URL.Query().Get("to"))
	}))
	r.Get("/projects", h.report(func(c call) (any, error) { return h.service.ProjectReport(c.Context(), c.tenantID) }))
	r.Get("/equipment", h.report(func(c call) (any, error) {
		return h.service.EquipmentReport(c.Context(), c.tenantID, c.URL.Query().Get("from"), c.URL.Query().Get("to"))
	}))
}

func (h *InvoiceHandler) report(read func(call) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { serve(w, r, h.logger, http.StatusOK, read) }
}
