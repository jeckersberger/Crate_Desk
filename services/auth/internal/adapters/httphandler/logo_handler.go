package httphandler

import (
	stderrors "errors"
	"io"
	"net/http"
	"strconv"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// LogoHandler serves and stores the company logo.
type LogoHandler struct {
	logos  *application.LogoService
	logger zerolog.Logger
}

// NewLogoHandler creates a new LogoHandler.
func NewLogoHandler(logos *application.LogoService, logger zerolog.Logger) *LogoHandler {
	return &LogoHandler{logos: logos, logger: logger.With().Str("handler", "logo").Logger()}
}

// write sends the image; no stored logo answers 204, which is not an error.
func (h *LogoHandler) write(w http.ResponseWriter, r *http.Request, logo *domain.TenantLogo, err error, cache string) {
	if err != nil {
		h.logger.Error().Err(err).Msg("company logo not readable")
		errors.HandleError(w, err)
		return
	}
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", cache)
	if logo == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	header.Set("ETag", `"`+logo.Version+`"`)
	if r.Header.Get("If-None-Match") == `"`+logo.Version+`"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	header.Set("Content-Type", logo.ContentType)
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Content-Length", strconv.Itoa(len(logo.Image)))
	_, _ = w.Write(logo.Image)
}

// Get returns the logo of the signed-in user's company.
func (h *LogoHandler) Get(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	logo, err := h.logos.Get(r.Context(), claims.TenantID)
	h.write(w, r, logo, err, "private, no-cache")
}

// Public returns the logo for the login page of a single-company installation.
func (h *LogoHandler) Public(w http.ResponseWriter, r *http.Request) {
	logo, err := h.logos.Public(r.Context())
	h.write(w, r, logo, err, "public, max-age=300")
}

// Save replaces the logo. The request body is the image file itself.
func (h *LogoHandler) Save(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	if err := requireRole(claims, domain.RoleAdmin, domain.RoleManager); err != nil {
		errors.HandleError(w, err)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, application.MaxLogoBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if stderrors.As(err, &tooLarge) {
			response.Error(w, http.StatusRequestEntityTooLarge, "LOGO_TOO_LARGE", "Das Logo ist zu groß. Erlaubt sind höchstens 2 MB.")
			return
		}
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Das Bild konnte nicht gelesen werden"))
		return
	}
	logo, err := h.logos.Save(r.Context(), claims.TenantID, data)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, logo)
}

// Delete removes the logo.
func (h *LogoHandler) Delete(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	if err := requireRole(claims, domain.RoleAdmin, domain.RoleManager); err != nil {
		errors.HandleError(w, err)
		return
	}
	if err := h.logos.Delete(r.Context(), claims.TenantID); err != nil {
		h.logger.Error().Err(err).Msg("company logo not deletable")
		errors.HandleError(w, err)
		return
	}
	response.NoContent(w)
}
