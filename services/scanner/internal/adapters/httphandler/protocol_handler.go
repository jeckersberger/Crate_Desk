package httphandler

import (
	"bytes"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/infrastructure/postgres"
	"io"
	"net/http"
	"strconv"
)

func evidenceJSONValue(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			token, err = d.Token()
			if err != nil {
				return err
			}
			key, ok := token.(string)
			if !ok || seen[key] {
				return apperrors.ErrBadRequest
			}
			seen[key] = true
			if err = evidenceJSONValue(d); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err = evidenceJSONValue(d); err != nil {
				return err
			}
		}
	default:
		return apperrors.ErrBadRequest
	}
	_, err = d.Token()
	return err
}
func decodeSessionEvidence(r *http.Request, target any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		return apperrors.ErrBadRequest
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if err = evidenceJSONValue(d); err != nil {
		return apperrors.ErrBadRequest
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return apperrors.ErrBadRequest
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return apperrors.ErrBadRequest
	}
	for _, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return apperrors.ErrBadRequest
		}
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(target); err != nil {
		return apperrors.ErrBadRequest
	}
	return nil
}
func (h *SessionHandler) Finalize(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" && claims.Role != "user" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || id == uuid.Nil || r.URL.RawQuery != "" {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	var command domain.FinalizeSession
	if err = decodeSessionEvidence(r, &command); err == nil {
		err = postgres.ValidateFinalize(command)
	}
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, created, err := h.sessionService.Finalize(r.Context(), claims.TenantID, claims.UserID, id, command)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if created {
		response.Created(w, result)
	} else {
		response.Success(w, result)
	}
}
func (h *SessionHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	filter := domain.SessionFilter{Page: 1, PerPage: 20}
	for key, values := range r.URL.Query() {
		if len(values) != 1 {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
		switch key {
		case "project_id":
			id, err := uuid.Parse(values[0])
			if err != nil || id == uuid.Nil {
				apperrors.HandleError(w, apperrors.ErrBadRequest)
				return
			}
			filter.ProjectID = id
		case "session_type":
			if values[0] != "checkout" && values[0] != "checkin" {
				apperrors.HandleError(w, apperrors.ErrBadRequest)
				return
			}
			filter.SessionType = values[0]
		case "page", "per_page":
			n, err := strconv.Atoi(values[0])
			if err != nil {
				apperrors.HandleError(w, apperrors.ErrBadRequest)
				return
			}
			if key == "page" {
				filter.Page = n
			} else {
				filter.PerPage = n
			}
		default:
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
	}
	if filter.ProjectID == uuid.Nil || filter.Page < 1 || filter.Page > 1000000 || filter.PerPage < 1 || filter.PerPage > 100 {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	result, total, err := h.sessionService.ListSessions(r.Context(), claims.TenantID, filter)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(struct {
		Data  []domain.SessionSummary `json:"data"`
		Meta  map[string]any          `json:"meta"`
		Error any                     `json:"error"`
	}{Data: result, Meta: map[string]any{"page": filter.Page, "per_page": filter.PerPage, "total": total}})
}
