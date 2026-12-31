package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/application"
)

// ReportHandler liefert die Auswertungen je Kunde und Gerät.
type ReportHandler struct{ service *application.ReportService }

func NewReportHandler(service *application.ReportService) *ReportHandler {
	return &ReportHandler{service: service}
}

// Routes: Finanzzahlen sehen nur admin und manager, überfälliges Material alle.
func (h *ReportHandler) Routes(r chi.Router) {
	r.Get("/api/v1/reporting/overdue-returns", report(func(r *http.Request, authorization string) (any, error) {
		return h.service.OverdueReturns(r.Context(), authorization)
	}))
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireRole("admin", "manager"))
		r.Get("/api/v1/reporting/customers", report(func(r *http.Request, authorization string) (any, error) {
			return h.service.Customers(r.Context(), authorization, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		}))
		r.Get("/api/v1/reporting/equipment", report(func(r *http.Request, authorization string) (any, error) {
			return h.service.Equipment(r.Context(), authorization, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		}))
		r.Get("/api/v1/reporting/unbilled", report(func(r *http.Request, authorization string) (any, error) {
			return h.service.Unbilled(r.Context(), authorization)
		}))
	})
}

func report(read func(r *http.Request, authorization string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if middleware.GetClaims(r.Context()) == nil {
			errors.HandleError(w, errors.ErrUnauthorized)
			return
		}
		result, err := read(r, r.Header.Get("Authorization"))
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		response.Success(w, result)
	}
}
