package httphandler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/application"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/domain"
)

type AuditLogHandler struct {
	service *application.AuditLogService
	logger  zerolog.Logger
}

func NewAuditLogHandler(service *application.AuditLogService, logger zerolog.Logger) *AuditLogHandler {
	return &AuditLogHandler{service: service, logger: logger.With().Str("handler", "audit_log").Logger()}
}

// Append stores an event reported by another service. The user is always the one
// of the access token. The gateway does not route this path.
func (h *AuditLogHandler) Append(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	var req application.AppendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}
	if err := h.service.Append(r.Context(), claims.TenantID, claims.UserID, req); err != nil {
		errors.HandleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseFilter(r *http.Request) (domain.AuditLogFilter, error) {
	query := r.URL.Query()
	filter := domain.AuditLogFilter{Action: query.Get("action"), EntityType: query.Get("entity_type")}
	for name, target := range map[string]**uuid.UUID{"entity_id": &filter.EntityID, "user_id": &filter.UserID} {
		if raw := query.Get(name); raw != "" {
			id, err := parseUUID(raw)
			if err != nil {
				return filter, err
			}
			*target = &id
		}
	}
	for name, target := range map[string]*time.Time{"from": &filter.From, "to": &filter.To} {
		if raw := query.Get(name); raw != "" {
			value, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return filter, errors.Wrap(errors.ErrBadRequest, "Ungültiger Zeitpunkt für '"+name+"' (erwartet RFC 3339)")
			}
			*target = value
		}
	}
	return filter, nil
}

// List returns entries, newest first.
func (h *AuditLogHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	filter, err := parseFilter(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	p := pagination.Parse(r)
	filter.Page, filter.PerPage = p.Page, p.PerPage
	items, total, err := h.service.List(r.Context(), claims.TenantID, filter)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: p.Page, PerPage: p.PerPage, Total: total})
}

func (h *AuditLogHandler) Get(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	entry, err := h.service.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, entry)
}

// Verify recomputes the whole hash chain of the tenant.
func (h *AuditLogHandler) Verify(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	result, err := h.service.Verify(r.Context(), claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

// Export returns the matching entries as CSV. The file is complete before it is
// sent, so a failure never looks like a short but valid export.
func (h *AuditLogHandler) Export(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	filter, err := parseFilter(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var file bytes.Buffer
	if err := h.service.ExportCSV(r.Context(), claims.TenantID, filter, &file); err != nil {
		errors.HandleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="protokoll.csv"`)
	if _, err := file.WriteTo(w); err != nil {
		h.logger.Warn().Err(err).Msg("audit export was not delivered")
	}
}
