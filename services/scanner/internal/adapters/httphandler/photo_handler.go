package httphandler

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const photoTooLarge = "Das Foto ist größer als 3 MB. Bitte ein kleineres Foto aufnehmen."

type PhotoHandler struct{ service *application.PhotoService }

func NewPhotoHandler(service *application.PhotoService) *PhotoHandler {
	return &PhotoHandler{service: service}
}
func photoID(r *http.Request, key string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, key))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apperrors.ErrBadRequest
	}
	return id, nil
}
func (h *PhotoHandler) Put(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" && claims.Role != "user" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	event, err := photoID(r, "eventID")
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	id, err := photoID(r, "photoID")
	if err != nil || r.URL.RawQuery != "" {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	if r.ContentLength > domain.PhotoMaxBytes {
		http.Error(w, language.Translate(language.Of(w), photoTooLarge), http.StatusRequestEntityTooLarge)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, domain.PhotoMaxBytes+1))
	if err != nil || len(raw) > domain.PhotoMaxBytes {
		var large *http.MaxBytesError
		if len(raw) > domain.PhotoMaxBytes || errors.As(err, &large) {
			http.Error(w, language.Translate(language.Of(w), photoTooLarge), http.StatusRequestEntityTooLarge)
		} else {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
		}
		return
	}
	photo, created, err := h.service.Put(r.Context(), claims.TenantID, claims.UserID, event, id, raw, r.Header.Get("Content-Type"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if created {
		response.Created(w, photo)
	} else {
		response.Success(w, photo)
	}
}
func (h *PhotoHandler) ListEvent(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	event, err := photoID(r, "eventID")
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.service.ListEvent(r.Context(), claims.TenantID, event)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.Success(w, result)
}
func (h *PhotoHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	filter := domain.PhotoFilter{Page: 1, PerPage: 20}
	for key, values := range r.URL.Query() {
		if len(values) != 1 {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
		switch key {
		case "equipment_id", "project_id":
			id, err := uuid.Parse(values[0])
			if err != nil || id == uuid.Nil {
				apperrors.HandleError(w, apperrors.ErrBadRequest)
				return
			}
			if key == "equipment_id" {
				filter.EquipmentID = &id
			} else {
				filter.ProjectID = &id
			}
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
	result, total, err := h.service.List(r.Context(), claims.TenantID, filter)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// Keep total explicitly present even for an empty scoped gallery.
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(struct {
		Data []domain.Photo `json:"data"`
		Meta struct {
			Page    int   `json:"page"`
			PerPage int   `json:"per_page"`
			Total   int64 `json:"total"`
		} `json:"meta"`
		Error any `json:"error"`
	}{Data: result, Meta: struct {
		Page    int   `json:"page"`
		PerPage int   `json:"per_page"`
		Total   int64 `json:"total"`
	}{filter.Page, filter.PerPage, total}})
}
func (h *PhotoHandler) Content(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	event, err := photoID(r, "eventID")
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	id, err := photoID(r, "photoID")
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	photo, raw, err := h.service.Content(r.Context(), claims.TenantID, event, id)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	sum := sha256.Sum256(raw)
	w.Header().Set("Content-Type", photo.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Digest", "sha-256="+base64.StdEncoding.EncodeToString(sum[:]))
	w.Header().Set("X-Content-SHA256", photo.SHA256)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

// Grant the larger body limit only to the exact raw photo PUT route, with both
// identities valid. All existing scanner requests retain their 1 MiB limit.
func scannerBodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(1 << 20)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if r.Method == http.MethodPut && len(parts) == 7 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "scanner" && parts[3] == "events" && parts[5] == "photos" {
			event, e := uuid.Parse(parts[4])
			id, p := uuid.Parse(parts[6])
			if e == nil && p == nil && event != uuid.Nil && id != uuid.Nil {
				limit = domain.PhotoMaxBytes
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}
