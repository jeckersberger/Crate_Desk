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
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

type insHarness struct {
	router    http.Handler
	polRepo   *mockPolicyRepo
	eqRepo    *mockInsuredEquipRepo
	claimRepo *mockClaimRepo
	userID    uuid.UUID
	tenantID  uuid.UUID
}

func newInsHarness() *insHarness {
	pRepo := &mockPolicyRepo{}
	eRepo := &mockInsuredEquipRepo{}
	cRepo := &mockClaimRepo{}
	logger := zerolog.Nop()

	pSvc := application.NewPolicyService(pRepo, logger)
	eSvc := application.NewEquipmentService(eRepo, pRepo, stubReferences{}, logger)
	cSvc := application.NewClaimService(cRepo, pRepo, stubReferences{}, logger)

	pH := httphandler.NewPolicyHandler(pSvc, logger)
	eH := httphandler.NewEquipmentHandler(eSvc, logger)
	cH := httphandler.NewClaimHandler(cSvc, logger)

	noop := func(next http.Handler) http.Handler { return next }
	hf := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	router := httphandler.NewRouter(pH, eH, cH, hf, hf, testutil.TestJWTMiddleware(), noop, noop, noop)
	return &insHarness{router: router, polRepo: pRepo, eqRepo: eRepo, claimRepo: cRepo, userID: uuid.New(), tenantID: uuid.New()}
}

func (h *insHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func TestListPolicies_OK(t *testing.T) {
	h := newInsHarness()
	h.polRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.PolicyFilter) ([]*domain.InsurancePolicy, int64, error) {
		return []*domain.InsurancePolicy{{ID: uuid.New(), Name: "All Risk"}}, 1, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/insurance-policies", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "All Risk")
}

func TestGetPolicy_NotFound(t *testing.T) {
	h := newInsHarness()
	h.polRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.InsurancePolicy, error) {
		return nil, fmt.Errorf("policy not found")
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/insurance-policies/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusNotFound)
}

func TestCreatePolicy_OK(t *testing.T) {
	h := newInsHarness()
	body := map[string]interface{}{"name": "Equipment All Risk", "provider": "Allianz", "coverage_type": "all_risk"}
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/insurance-policies", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusCreated)
}

func TestListInsuredEquipment_OK(t *testing.T) {
	h := newInsHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/insurance-policies/"+uuid.New().String()+"/equipment", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestListClaims_OK(t *testing.T) {
	h := newInsHarness()
	h.claimRepo.listFn = func(_ context.Context, _ uuid.UUID, _ domain.ClaimFilter) ([]*domain.InsuranceClaim, int64, error) {
		return []*domain.InsuranceClaim{{ID: uuid.New(), Status: "reported"}}, 1, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/insurance-claims", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestGetClaim_NotFound(t *testing.T) {
	h := newInsHarness()
	h.claimRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.InsuranceClaim, error) {
		return nil, fmt.Errorf("claim not found")
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/insurance-claims/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusNotFound)
}

func TestCreateClaim_OK(t *testing.T) {
	h := newInsHarness()
	body := map[string]interface{}{"policy_id": uuid.New().String(), "description": "Speaker damaged", "damage_amount": 50000}
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/insurance-claims", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusCreated)
}

func TestListPolicies_Unauthorized(t *testing.T) {
	h := newInsHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/insurance-policies", nil)
	testutil.AssertStatus(t, h.do(req), http.StatusUnauthorized)
}

func TestWriteRoutes_RequireManager(t *testing.T) {
	h := newInsHarness()
	policy, claim := "/api/v1/insurance-policies/"+uuid.NewString(), "/api/v1/insurance-claims/"+uuid.NewString()
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/insurance-policies"},
		{http.MethodPut, policy},
		{http.MethodPost, policy + "/equipment"},
		{http.MethodDelete, policy + "/equipment/" + uuid.NewString()},
		{http.MethodPost, "/api/v1/insurance-claims"},
		{http.MethodPut, claim},
		{http.MethodPatch, claim + "/status"},
	} {
		req := testutil.WithAuth(testutil.NewJSONRequest(route.method, route.path, map[string]any{}), h.userID, h.tenantID, "a@t.de", "user")
		if w := h.do(req); w.Code != http.StatusForbidden {
			t.Errorf("%s %s: got %d, want 403", route.method, route.path, w.Code)
		}
	}
}

func TestInvalidTransition_IsConflictWithReadableMessage(t *testing.T) {
	h := newInsHarness()
	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/insurance-claims/"+uuid.NewString()+"/status", map[string]any{"status": "closed", "amount": 100})
	w := h.do(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "manager"))
	testutil.AssertStatus(t, w, http.StatusConflict)
	testutil.AssertBodyContains(t, w, "Dieser Statuswechsel ist nicht erlaubt")
}
