package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/ai/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/ai/internal/application"
)

func aiRouter(key, ollamaURL string) http.Handler {
	logger := zerolog.Nop()
	provider := application.NewClaudeProvider(key, "test-model", logger)
	packlists := application.NewPacklistService(application.PacklistConfig{AIEnabled: true, OllamaBaseURL: ollamaURL}, logger)
	noop := func(next http.Handler) http.Handler { return next }
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	return httphandler.NewRouter(
		httphandler.NewPredictionHandler(application.NewPredictionService(&mockPredRepo{}, logger), logger),
		httphandler.NewSuggestionHandler(application.NewSuggestionService(&mockSugRepo{}, logger), logger),
		httphandler.NewTrainingDataHandler(application.NewTrainingDataService(&mockTDRepo{}, logger), logger),
		httphandler.NewAIProviderHandler(provider, application.NewSmartAssetService(provider, logger), logger),
		httphandler.NewPacklistHandler(packlists, logger),
		ok, ok, testutil.TestJWTMiddleware(), noop, noop, noop)
}

func postAI(t *testing.T, router http.Handler, role, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	req := testutil.NewJSONRequest("POST", path, body)
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), uuid.New(), "person@example.invalid", role))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestCompleteWithoutProviderKey(t *testing.T) {
	w := postAI(t, aiRouter("", ""), "user", "/api/v1/ai/complete", map[string]any{"user_message": "Hallo"})
	testutil.AssertStatus(t, w, http.StatusServiceUnavailable)
	testutil.AssertBodyContains(t, w, "AI_NOT_CONFIGURED")
}

func TestCompleteRejectsEmptyAndOversizedText(t *testing.T) {
	for _, text := range []string{"  ", strings.Repeat("a", 20001)} {
		w := postAI(t, aiRouter("", ""), "user", "/api/v1/ai/complete", map[string]any{"user_message": text})
		testutil.AssertStatus(t, w, http.StatusBadRequest)
	}
}

func TestCompleteIsForbiddenForViewers(t *testing.T) {
	w := postAI(t, aiRouter("", ""), "viewer", "/api/v1/ai/complete", map[string]any{"user_message": "Hallo"})
	testutil.AssertStatus(t, w, http.StatusForbidden)
}

func TestPacklistNeverInventsSuggestions(t *testing.T) {
	answers := map[string]http.HandlerFunc{
		"model unavailable": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"unusable answer": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"response":"keine Ahnung"}`))
		},
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			model := httptest.NewServer(answer)
			defer model.Close()
			w := postAI(t, aiRouter("", model.URL), "manager", "/api/v1/ai/packlist/suggest", map[string]any{
				"project":    map[string]any{"project_id": uuid.NewString(), "title": "Test"},
				"candidates": []map[string]any{{"equipment_type_id": "a", "name": "Lampe", "available_qty": 3}},
			})
			testutil.AssertStatus(t, w, http.StatusBadGateway)
			testutil.AssertBodyNotContains(t, w, "suggestions")
		})
	}
}
