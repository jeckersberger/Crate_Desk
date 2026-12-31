package httphandler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/ai/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/ai/internal/application"
	"github.com/jeckersberger/EquipFlow/services/ai/internal/domain"
)

type aiHarness struct {
	router   http.Handler
	predRepo *mockPredRepo
	sugRepo  *mockSugRepo
	tdRepo   *mockTDRepo
	userID   uuid.UUID
	tenantID uuid.UUID
}

func newAIHarness() *aiHarness {
	pR := &mockPredRepo{}
	sR := &mockSugRepo{}
	tR := &mockTDRepo{}
	logger := zerolog.Nop()

	predSvc := application.NewPredictionService(pR, logger)
	sugSvc := application.NewSuggestionService(sR, logger)
	tdSvc := application.NewTrainingDataService(tR, logger)
	provider := application.NewClaudeProvider("test-key", "test-model", logger)
	smartSvc := application.NewSmartAssetService(provider, logger)
	packSvc := application.NewPacklistService(application.PacklistConfig{AIEnabled: false}, logger)

	predH := httphandler.NewPredictionHandler(predSvc, logger)
	sugH := httphandler.NewSuggestionHandler(sugSvc, logger)
	tdH := httphandler.NewTrainingDataHandler(tdSvc, logger)
	aiH := httphandler.NewAIProviderHandler(provider, smartSvc, logger)
	packH := httphandler.NewPacklistHandler(packSvc, logger)

	noop := func(next http.Handler) http.Handler { return next }
	hf := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	router := httphandler.NewRouter(predH, sugH, tdH, aiH, packH, hf, hf,
		testutil.TestJWTMiddleware(), noop, noop, noop)

	return &aiHarness{router: router, predRepo: pR, sugRepo: sR, tdRepo: tR, userID: uuid.New(), tenantID: uuid.New()}
}

func (h *aiHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func TestListPredictions_OK(t *testing.T) {
	h := newAIHarness()
	h.predRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.PredictionFilter) ([]*domain.AIPrediction, int64, error) {
		return []*domain.AIPrediction{{ID: uuid.New(), Type: "demand"}}, 1, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai-predictions", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "demand")
}

func TestGetPrediction_NotFound(t *testing.T) {
	h := newAIHarness()
	h.predRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.AIPrediction, error) {
		return nil, fmt.Errorf("prediction not found")
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai-predictions/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusNotFound)
}

func TestCreatePrediction_OK(t *testing.T) {
	h := newAIHarness()
	body := map[string]interface{}{"type": "demand", "prediction": map[string]interface{}{"qty": 10}, "confidence": 0.85}
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/ai-predictions", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusCreated)
}

func TestListSuggestions_OK(t *testing.T) {
	h := newAIHarness()
	h.sugRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.SuggestionFilter) ([]*domain.AISuggestion, int64, error) {
		return []*domain.AISuggestion{{ID: uuid.New(), Title: "Add speakers"}}, 1, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai-suggestions", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Add speakers")
}

func TestCreateSuggestion_OK(t *testing.T) {
	h := newAIHarness()
	body := map[string]interface{}{"type": "packlist", "title": "Add monitors", "data": map[string]interface{}{}}
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/ai-suggestions", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusCreated)
}

func TestAcceptSuggestion_OK(t *testing.T) {
	h := newAIHarness()
	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/ai-suggestions/"+uuid.New().String()+"/accept", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestDismissSuggestion_OK(t *testing.T) {
	h := newAIHarness()
	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/ai-suggestions/"+uuid.New().String()+"/dismiss", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestListTrainingData_OK(t *testing.T) {
	h := newAIHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai-training-data", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestAIStatus_OK(t *testing.T) {
	h := newAIHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai/status", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "configured")
}

func TestAIReadyz_Disabled(t *testing.T) {
	h := newAIHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai/readyz", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	// AI is disabled in test config, so readyz returns 503.
	testutil.AssertStatus(t, h.do(req), http.StatusServiceUnavailable)
}

func TestAIMeta_OK(t *testing.T) {
	h := newAIHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai/meta", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestListPredictions_Unauthorized(t *testing.T) {
	h := newAIHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/ai-predictions", nil)
	testutil.AssertStatus(t, h.do(req), http.StatusUnauthorized)
}
