package httphandler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/document/internal/application"
)

var unsafeDownloadName = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// DocumentHandler handles document HTTP endpoints.
type DocumentHandler struct {
	documentService *application.DocumentService
	logger          zerolog.Logger
}

// NewDocumentHandler creates a new DocumentHandler.
func NewDocumentHandler(
	documentService *application.DocumentService,
	logger zerolog.Logger,
) *DocumentHandler {
	return &DocumentHandler{
		documentService: documentService,
		logger:          logger.With().Str("handler", "document").Logger(),
	}
}

// ---------------------------------------------------------------------------
// Endpoints
// ---------------------------------------------------------------------------

// Create handles POST /api/v1/documents — Dokument erstellen.
func (h *DocumentHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req application.CreateDocumentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request-Body"))
		return
	}

	doc, err := h.documentService.Create(r.Context(), claims.TenantID, &claims.UserID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, doc)
}

// List handles GET /api/v1/documents — Alle Dokumente.
func (h *DocumentHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	docs, err := h.documentService.List(r.Context(), claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, docs)
}

// GetByID handles GET /api/v1/documents/{id} — Dokument abrufen.
func (h *DocumentHandler) GetByID(w http.ResponseWriter, r *http.Request) {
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

	doc, err := h.documentService.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, doc)
}

// Download returns the persisted document content as an authenticated attachment.
func (h *DocumentHandler) Download(w http.ResponseWriter, r *http.Request) {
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
	doc, err := h.documentService.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if doc.Content == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrNotFound, "Dokument enthält keinen herunterladbaren Inhalt"))
		return
	}
	mimeType := strings.TrimSpace(doc.MimeType)
	if mimeType == "" {
		mimeType = "text/plain; charset=utf-8"
	}
	name := unsafeDownloadName.ReplaceAllString(strings.TrimSpace(doc.DocumentNumber), "-")
	name = strings.Trim(name, ".-")
	if name == "" {
		name = doc.ID.String()
	}
	if !strings.Contains(name, ".") {
		if strings.Contains(mimeType, "html") {
			name += ".html"
		} else {
			name += ".txt"
		}
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len([]byte(doc.Content))))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(doc.Content))
}
