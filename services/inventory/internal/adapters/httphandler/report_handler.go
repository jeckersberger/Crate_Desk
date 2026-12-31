package httphandler

import (
	"context"
	"net/http"
	"time"
	_ "time/tzdata" // Europe/Berlin without system data

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const maxReportDays = 3700

// ReportStore evaluates rentals for the reporting service.
type ReportStore interface {
	EquipmentUsage(ctx context.Context, tenant uuid.UUID, from, to, today string) ([]domain.EquipmentUsage, error)
	OutstandingRentals(ctx context.Context, tenant uuid.UUID) ([]domain.OutstandingRental, error)
}

type reportHandler struct{ store ReportStore }

func registerReports(r chi.Router, store ReportStore) {
	h := &reportHandler{store}
	r.With(middleware.RequireRole("admin", "manager")).Get("/api/v1/rental/report/equipment", h.equipment)
	r.Get("/api/v1/rental/report/outstanding", h.outstanding)
}

func berlinToday() string {
	now := time.Now()
	if zone, err := time.LoadLocation("Europe/Berlin"); err == nil {
		now = now.In(zone)
	}
	return now.Format(time.DateOnly)
}

func (h *reportHandler) equipment(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	from, fromErr := time.Parse(time.DateOnly, r.URL.Query().Get("from"))
	to, toErr := time.Parse(time.DateOnly, r.URL.Query().Get("to"))
	if fromErr != nil || toErr != nil || to.Before(from) || to.Sub(from) > maxReportDays*24*time.Hour {
		apperrors.HandleError(w, apperrors.Wrap(apperrors.ErrBadRequest, "Der Zeitraum ist ungültig (höchstens 10 Jahre)."))
		return
	}
	result, err := h.store.EquipmentUsage(r.Context(), claims.TenantID, from.Format(time.DateOnly), to.Format(time.DateOnly), berlinToday())
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *reportHandler) outstanding(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	result, err := h.store.OutstandingRentals(r.Context(), claims.TenantID)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
