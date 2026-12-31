package httphandler

import (
	"context"
	stderrors "errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
)

// TimeTrackingHandler handles time tracking HTTP endpoints.
type TimeTrackingHandler struct {
	service *application.TimeTrackingService
	logger  zerolog.Logger
}

// NewTimeTrackingHandler creates a new TimeTrackingHandler.
func NewTimeTrackingHandler(service *application.TimeTrackingService, logger zerolog.Logger) *TimeTrackingHandler {
	return &TimeTrackingHandler{service: service, logger: logger.With().Str("handler", "time_tracking").Logger()}
}

func (h *TimeTrackingHandler) fail(w http.ResponseWriter, err error) {
	var known *errors.AppError
	if !stderrors.As(err, &known) {
		h.logger.Error().Err(err).Msg("time tracking request failed")
	}
	errors.HandleError(w, err)
}

// handle checks the sign-in, runs the use case and writes its result.
func (h *TimeTrackingHandler) handle(w http.ResponseWriter, r *http.Request, status int, run func(application.Caller) (any, error)) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	result, err := run(application.Caller{Actor: actorOf(claims), TenantID: claims.TenantID, Authorization: r.Header.Get("Authorization")})
	if err != nil {
		h.fail(w, err)
		return
	}
	if status == http.StatusCreated {
		response.Created(w, result)
		return
	}
	response.Success(w, result)
}

// change reads the request body strictly and runs a writing use case.
func change[T, R any](h *TimeTrackingHandler, status int, run func(context.Context, application.Caller, T) (R, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.handle(w, r, status, func(caller application.Caller) (any, error) {
			var input T
			if err := decodeStrict(r, &input); err != nil {
				return nil, err
			}
			return run(r.Context(), caller, input)
		})
	}
}

// changeEntry does the same for an existing entry.
func changeEntry[T, R any](h *TimeTrackingHandler, run func(context.Context, application.Caller, uuid.UUID, T) (R, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.handle(w, r, http.StatusOK, func(caller application.Caller) (any, error) {
			id, err := parseUUID(chi.URLParam(r, "entryId"))
			if err != nil {
				return nil, err
			}
			var input T
			if err := decodeStrict(r, &input); err != nil {
				return nil, err
			}
			return run(r.Context(), caller, id, input)
		})
	}
}

// CheckIn handles POST /api/v1/crew/time-tracking/check-in
func (h *TimeTrackingHandler) CheckIn(w http.ResponseWriter, r *http.Request) {
	change(h, http.StatusCreated, h.service.CheckIn)(w, r)
}

// StartBreak handles POST /api/v1/crew/time-tracking/break-start
func (h *TimeTrackingHandler) StartBreak(w http.ResponseWriter, r *http.Request) {
	change(h, http.StatusOK, h.service.StartBreak)(w, r)
}

// EndBreak handles POST /api/v1/crew/time-tracking/break-end
func (h *TimeTrackingHandler) EndBreak(w http.ResponseWriter, r *http.Request) {
	change(h, http.StatusOK, h.service.EndBreak)(w, r)
}

// CheckOut handles POST /api/v1/crew/time-tracking/check-out
func (h *TimeTrackingHandler) CheckOut(w http.ResponseWriter, r *http.Request) {
	change(h, http.StatusOK, h.service.CheckOut)(w, r)
}

// CreateEntry handles POST /api/v1/crew/time-tracking/entries
func (h *TimeTrackingHandler) CreateEntry(w http.ResponseWriter, r *http.Request) {
	change(h, http.StatusCreated, h.service.CreateManualEntry)(w, r)
}

// UpdateEntry handles PUT /api/v1/crew/time-tracking/entries/{entryId}
func (h *TimeTrackingHandler) UpdateEntry(w http.ResponseWriter, r *http.Request) {
	changeEntry(h, h.service.Correct)(w, r)
}

// CancelEntry handles POST /api/v1/crew/time-tracking/entries/{entryId}/cancel
func (h *TimeTrackingHandler) CancelEntry(w http.ResponseWriter, r *http.Request) {
	changeEntry(h, h.service.Cancel)(w, r)
}

// GetActive handles GET /api/v1/crew/time-tracking/active/{memberId}; null means no running timer.
func (h *TimeTrackingHandler) GetActive(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, http.StatusOK, func(caller application.Caller) (any, error) {
		memberID, err := parseUUID(chi.URLParam(r, "memberId"))
		if err != nil {
			return nil, err
		}
		return h.service.GetActiveEntry(r.Context(), caller, memberID)
	})
}

// History handles GET /api/v1/crew/time-tracking/entries/{entryId}/events
func (h *TimeTrackingHandler) History(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, http.StatusOK, func(caller application.Caller) (any, error) {
		id, err := parseUUID(chi.URLParam(r, "entryId"))
		if err != nil {
			return nil, err
		}
		return h.service.History(r.Context(), caller, id)
	})
}

func timeQuery(r *http.Request) (application.TimeQuery, error) {
	values := r.URL.Query()
	query := application.TimeQuery{From: values.Get("from"), To: values.Get("to")}
	var err error
	if query.MemberID, err = optionalUUID(values.Get("member_id")); err != nil {
		return query, err
	}
	query.ProjectID, err = optionalUUID(values.Get("project_id"))
	return query, err
}

// ListEntries handles GET /api/v1/crew/time-tracking/entries?member_id=&project_id=&from=&to=
func (h *TimeTrackingHandler) ListEntries(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, http.StatusOK, func(caller application.Caller) (any, error) {
		query, err := timeQuery(r)
		if err != nil {
			return nil, err
		}
		return h.service.ListEntries(r.Context(), caller, query)
	})
}

// Summary handles GET /api/v1/crew/time-tracking/summary with the filters of the list.
func (h *TimeTrackingHandler) Summary(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, http.StatusOK, func(caller application.Caller) (any, error) {
		query, err := timeQuery(r)
		if err != nil {
			return nil, err
		}
		return h.service.Summary(r.Context(), caller, query)
	})
}

// Export handles GET /api/v1/crew/time-tracking/export with the filters of the list.
func (h *TimeTrackingHandler) Export(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	query, err := timeQuery(r)
	if err != nil {
		h.fail(w, err)
		return
	}
	data, err := h.service.ExportCSV(r.Context(), application.Caller{Actor: actorOf(claims), TenantID: claims.TenantID, Authorization: r.Header.Get("Authorization")}, query)
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="arbeitszeiten-`+time.Now().Format("2006-01-02")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
