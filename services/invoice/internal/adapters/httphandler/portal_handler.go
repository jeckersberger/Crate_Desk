package httphandler

import (
	stderrors "errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
)

// maxFailedAttempts gilt je Absender und 10 Minuten. Der Schlüssel hat 256 Bit
// Zufall; die Grenze hält zusätzlich automatisches Durchprobieren auf.
const maxFailedAttempts = 30

var errTooMany = errors.New("RATE_LIMITED", "Zu viele Versuche. Bitte in einigen Minuten erneut versuchen.", http.StatusTooManyRequests)

// PortalHandler handles public (unauthenticated) customer portal endpoints.
type PortalHandler struct {
	service *application.QuoteService
	limiter *attemptLimiter
	logger  zerolog.Logger
}

// NewPortalHandler creates a new PortalHandler.
func NewPortalHandler(service *application.QuoteService, logger zerolog.Logger) *PortalHandler {
	return &PortalHandler{service: service, limiter: newAttemptLimiter(maxFailedAttempts), logger: logger.With().Str("handler", "portal").Logger()}
}

// public begrenzt Fehlversuche und verhindert Zwischenspeichern und Weitergabe des Links.
func (h *PortalHandler) public(w http.ResponseWriter, r *http.Request, fn func(token string) (any, error)) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	client := middleware.ClientIP(r)
	if h.limiter.blocked(client) {
		w.Header().Set("Retry-After", "600")
		errors.HandleError(w, errTooMany)
		return
	}
	result, err := fn(chi.URLParam(r, "token"))
	if err != nil {
		var appErr *errors.AppError
		if stderrors.As(err, &appErr) && appErr.HTTPStatus < http.StatusInternalServerError {
			h.limiter.add(client)
		}
		fail(w, r, h.logger, err)
		return
	}
	if file, ok := result.(pdfFile); ok {
		writeFile(w, file.name+".pdf", "application/pdf", file.data)
		return
	}
	response.Success(w, result)
}

// GetPublicQuote liefert die Kundenansicht eines Angebots.
func (h *PortalHandler) GetPublicQuote(w http.ResponseWriter, r *http.Request) {
	h.public(w, r, func(token string) (any, error) { return h.service.GetPublic(r.Context(), token) })
}

// GetPublicPDF liefert das Angebot als PDF.
func (h *PortalHandler) GetPublicPDF(w http.ResponseWriter, r *http.Request) {
	h.public(w, r, func(token string) (any, error) {
		number, raw, err := h.service.PublicPDF(r.Context(), token)
		if err != nil {
			return nil, err
		}
		return pdfFile{number, raw}, nil
	})
}

// RespondToQuote speichert Annahme oder Ablehnung genau einmal.
func (h *PortalHandler) RespondToQuote(w http.ResponseWriter, r *http.Request) {
	h.public(w, r, func(token string) (any, error) {
		var req struct {
			Response string `json:"response"`
			Message  string `json:"message"`
		}
		if err := decodeBody(r, &req); err != nil {
			return nil, err
		}
		return h.service.RespondViaPortal(r.Context(), token, req.Response, req.Message)
	})
}
