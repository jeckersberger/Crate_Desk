package httphandler

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/application"
)

// TemplateHandler handles workflow template HTTP endpoints.
type TemplateHandler struct {
	defService *application.DefinitionService
	logger     zerolog.Logger
}

// NewTemplateHandler creates a new TemplateHandler.
func NewTemplateHandler(
	defService *application.DefinitionService,
	logger zerolog.Logger,
) *TemplateHandler {
	return &TemplateHandler{
		defService: defService,
		logger:     logger.With().Str("handler", "template").Logger(),
	}
}

// ListTemplates handles GET /api/v1/workflow-templates — list available templates.
func (h *TemplateHandler) ListTemplates(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	templates := h.defService.ListTemplates()
	response.Success(w, templates)
}

// createFromTemplateRequest is the request body for creating a definition from a template.
type createFromTemplateRequest struct {
	TemplateName string `json:"template_name"`
}

// CreateFromTemplate handles POST /api/v1/workflow-definitions/from-template — create from template.
func (h *TemplateHandler) CreateFromTemplate(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req createFromTemplateRequest
	if err := decodeBody(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}

	def, err := h.defService.CreateFromTemplate(r.Context(), callerFrom(r, claims), req.TemplateName, language.Of(w))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Created(w, def)
}
