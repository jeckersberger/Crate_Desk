package httphandler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/document/internal/application"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// maxCoverIDs is one full list page of equipment (or types) per request.
const maxCoverIDs = 100

// PhotoHandler handles the photos of equipment and equipment types.
type PhotoHandler struct {
	photos *application.PhotoService
	logger zerolog.Logger
}

// NewPhotoHandler creates a new PhotoHandler.
func NewPhotoHandler(photos *application.PhotoService, logger zerolog.Logger) *PhotoHandler {
	return &PhotoHandler{photos: photos, logger: logger.With().Str("handler", "photo").Logger()}
}

func (h *PhotoHandler) fail(w http.ResponseWriter, err error) {
	h.logger.Warn().Err(err).Msg("photo request failed")
	errors.HandleError(w, err)
}

// Create handles POST /api/v1/photos (multipart/form-data with the parts
// reference_id, reference_type and file).
func (h *PhotoHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	allowSlowTransfer(w)
	upload, err := readUpload(r, domain.MaxPhotoSize, domain.ErrPhotoTooLarge)
	if err != nil {
		h.fail(w, err)
		return
	}
	photo, err := h.photos.Create(r.Context(), claims.TenantID, claims.UserID,
		domain.PhotoReference{ReferenceType: upload.ReferenceType, ReferenceID: upload.ReferenceID}, upload.Content)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Created(w, photo)
}

// List handles GET /api/v1/photos?reference_type=…&reference_id=…
func (h *PhotoHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	id, err := parseUUID(r.URL.Query().Get("reference_id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	photos, err := h.photos.List(r.Context(), claims.TenantID, domain.PhotoReference{ReferenceType: r.URL.Query().Get("reference_type"), ReferenceID: id})
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, photos)
}

// Covers handles GET /api/v1/photos/covers?equipment=id,id&types=id,id and
// returns the title pictures of a whole list page with one query.
func (h *PhotoHandler) Covers(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	equipment, err := idList(r.URL.Query().Get("equipment"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	types, err := idList(r.URL.Query().Get("types"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	covers, err := h.photos.Covers(r.Context(), claims.TenantID, equipment, types)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, covers)
}

func idList(value string) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	if value == "" {
		return ids, nil
	}
	parts := strings.Split(value, ",")
	if len(parts) > maxCoverIDs {
		return nil, errors.Wrap(errors.ErrBadRequest, "Es sind höchstens 100 Einträge je Anfrage erlaubt")
	}
	for _, part := range parts {
		id, err := parseUUID(part)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// Large handles GET /api/v1/photos/{id}/large.
func (h *PhotoHandler) Large(w http.ResponseWriter, r *http.Request) { h.image(w, r, false) }

// Thumbnail handles GET /api/v1/photos/{id}/thumbnail.
func (h *PhotoHandler) Thumbnail(w http.ResponseWriter, r *http.Request) { h.image(w, r, true) }

// image serves one version. The bytes behind an address never change, so the
// browser may keep them for good.
func (h *PhotoHandler) image(w http.ResponseWriter, r *http.Request, thumbnail bool) {
	claims, id, ok := h.target(w, r)
	if !ok {
		return
	}
	content, err := h.photos.Image(r.Context(), claims.TenantID, id, thumbnail)
	if err != nil {
		h.fail(w, err)
		return
	}
	etag := `"` + id.String() + `"`
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "private, max-age=31536000, immutable")
	header.Add("Vary", "Authorization")
	header.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	header.Set("Content-Type", "image/jpeg")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Content-Length", strconv.Itoa(len(content)))
	_, _ = w.Write(content)
}

// Reorder handles PUT /api/v1/photos/order. The first id becomes the title picture.
func (h *PhotoHandler) Reorder(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	var req struct {
		domain.PhotoReference
		PhotoIDs []uuid.UUID `json:"photo_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.ErrBadRequest)
		return
	}
	photos, err := h.photos.Reorder(r.Context(), claims.TenantID, req.PhotoReference, req.PhotoIDs)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, photos)
}

// Update handles PATCH /api/v1/photos/{id}; only shop_visible can change.
func (h *PhotoHandler) Update(w http.ResponseWriter, r *http.Request) {
	claims, id, ok := h.target(w, r)
	if !ok {
		return
	}
	var req struct {
		ShopVisible *bool `json:"shop_visible"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ShopVisible == nil {
		errors.HandleError(w, errors.ErrBadRequest)
		return
	}
	photo, err := h.photos.SetShopVisible(r.Context(), claims.TenantID, id, *req.ShopVisible)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, photo)
}

// Delete handles DELETE /api/v1/photos/{id}.
func (h *PhotoHandler) Delete(w http.ResponseWriter, r *http.Request) {
	claims, id, ok := h.target(w, r)
	if !ok {
		return
	}
	if err := h.photos.Delete(r.Context(), claims.TenantID, claims.UserID, id); err != nil {
		h.fail(w, err)
		return
	}
	response.NoContent(w)
}

// target returns the caller and the photo id of the address.
func (h *PhotoHandler) target(w http.ResponseWriter, r *http.Request) (*middleware.Claims, uuid.UUID, bool) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return nil, uuid.Nil, false
	}
	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return nil, uuid.Nil, false
	}
	return claims, id, true
}
