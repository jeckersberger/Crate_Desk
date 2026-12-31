package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/ai/internal/application"
)

// AIProviderHandler exposes HTTP endpoints for direct AI completion and the
// smart-asset auto-fill feature.
type AIProviderHandler struct {
	provider      *application.ClaudeProvider
	smartAssetSvc *application.SmartAssetService
	logger        zerolog.Logger
}

// NewAIProviderHandler creates a new handler wired to the Claude provider and
// the smart-asset service.
func NewAIProviderHandler(
	provider *application.ClaudeProvider,
	smartAssetSvc *application.SmartAssetService,
	logger zerolog.Logger,
) *AIProviderHandler {
	return &AIProviderHandler{
		provider:      provider,
		smartAssetSvc: smartAssetSvc,
		logger:        logger.With().Str("handler", "ai_provider").Logger(),
	}
}

// ---------------------------------------------------------------------------
// POST /api/v1/ai/complete
// ---------------------------------------------------------------------------

type completeRequest struct {
	SystemPrompt string `json:"system_prompt"`
	UserMessage  string `json:"user_message"`
	MaxTokens    int    `json:"max_tokens"`
}

// Complete handles general AI completion requests.
func (h *AIProviderHandler) Complete(w http.ResponseWriter, r *http.Request) {
	var req completeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	if strings.TrimSpace(req.UserMessage) == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Bitte einen Text eingeben"))
		return
	}
	if utf8.RuneCountInString(req.UserMessage)+utf8.RuneCountInString(req.SystemPrompt) > maxPromptRunes || req.MaxTokens < 0 || req.MaxTokens > maxAnswerTokens {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Der Text ist zu lang"))
		return
	}

	aiReq := application.AIRequest{
		SystemPrompt: req.SystemPrompt,
		UserMessage:  req.UserMessage,
		MaxTokens:    req.MaxTokens,
	}

	aiResp, err := h.provider.Complete(r.Context(), aiReq)
	if err != nil {
		h.fail(w, err, "AI completion failed")
		return
	}

	response.Success(w, aiResp)
}

// ---------------------------------------------------------------------------
// POST /api/v1/ai/smart-asset
// ---------------------------------------------------------------------------

// SmartAsset handles equipment auto-fill requests.
func (h *AIProviderHandler) SmartAsset(w http.ResponseWriter, r *http.Request) {
	var req application.SmartAssetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültige Anfrage"))
		return
	}

	result, err := h.smartAssetSvc.Generate(r.Context(), req)
	if err != nil {
		h.fail(w, err, "smart asset generation failed")
		return
	}

	response.Success(w, result)
}

// ---------------------------------------------------------------------------
// GET /api/v1/ai/status
// ---------------------------------------------------------------------------

type aiStatusResponse struct {
	Configured bool   `json:"configured"`
	Model      string `json:"model,omitempty"`
}

// Limits keep a single request from causing unexpected provider costs.
const (
	maxPromptRunes  = 20000
	maxAnswerTokens = 4096
)

// fail logs the cause and answers without passing provider details to the client.
func (h *AIProviderHandler) fail(w http.ResponseWriter, err error, message string) {
	switch {
	case stderrors.Is(err, application.ErrNotConfigured):
		response.Error(w, http.StatusServiceUnavailable, "AI_NOT_CONFIGURED", "Auf diesem Server ist kein KI-Zugang eingerichtet.")
	case stderrors.Is(err, application.ErrDescriptionRequired):
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Bitte eine Beschreibung eingeben"))
	case stderrors.Is(err, application.ErrDeclined):
		response.Error(w, http.StatusUnprocessableEntity, "AI_DECLINED", "Die KI beantwortet diese Frage nicht. Bitte anders formulieren.")
	default:
		h.logger.Error().Err(err).Msg(message)
		response.Error(w, http.StatusBadGateway, "AI_ERROR", "Der KI-Anbieter hat keine brauchbare Antwort geliefert. Bitte später erneut versuchen.")
	}
}

// Status reports whether the AI provider is configured (API key present).
func (h *AIProviderHandler) Status(w http.ResponseWriter, r *http.Request) {
	configured := h.provider.IsConfigured()
	resp := aiStatusResponse{
		Configured: configured,
	}
	if configured {
		resp.Model = h.provider.ModelName()
	}
	response.Success(w, resp)
}
