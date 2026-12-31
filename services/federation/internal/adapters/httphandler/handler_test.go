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
	"github.com/jeckersberger/EquipFlow/services/federation/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/application"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/lending"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

type fedHarness struct {
	router   http.Handler
	partnerR *mockPartnerRepo
	requestR *mockRequestRepo
	userID   uuid.UUID
	tenantID uuid.UUID
}

func newFedHarness() *fedHarness {
	pR := &mockPartnerRepo{}
	rR := &mockRequestRepo{}
	logger := zerolog.Nop()

	pSvc := application.NewPartnerService(pR, logger)
	rSvc := application.NewRequestService(rR, pR, stubProjects{}, logger)

	pH := httphandler.NewPartnerHandler(pSvc, logger)
	rH := httphandler.NewRequestHandler(rSvc, logger)

	link, err := peer.New(nil, peer.Config{}, logger)
	if err != nil {
		panic(err)
	}
	cH := httphandler.NewConnectionHandler(link, logger)

	noop := func(next http.Handler) http.Handler { return next }
	hf := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	lH := httphandler.NewLoanHandler(lending.New(nil, link, lending.Services{}, stubProjects{}, nil, logger), logger)
	router := httphandler.NewRouter(pH, lH, rH, cH, hf, hf, testutil.TestJWTMiddleware(), noop, noop, noop)
	return &fedHarness{router: router, partnerR: pR, requestR: rR, userID: uuid.New(), tenantID: uuid.New()}
}

func (h *fedHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func TestListPartners_OK(t *testing.T) {
	h := newFedHarness()
	h.partnerR.listFn = func(_ context.Context, _ uuid.UUID, _ domain.PartnerFilter) ([]*domain.FederationPartner, int64, error) {
		return []*domain.FederationPartner{{ID: uuid.New(), PartnerName: "Acme"}}, 1, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/federation-partners", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Acme")
}

func TestGetPartner_NotFound(t *testing.T) {
	h := newFedHarness()
	h.partnerR.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.FederationPartner, error) {
		return nil, fmt.Errorf("partner not found")
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/federation-partners/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusNotFound)
}

func TestCreatePartner_OK(t *testing.T) {
	h := newFedHarness()
	body := map[string]interface{}{"partner_name": "StageCo", "partner_url": "https://stage.co"}
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/federation-partners", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusCreated)
}

func TestListRequests_OK(t *testing.T) {
	h := newFedHarness()
	h.requestR.listFn = func(_ context.Context, _ uuid.UUID, _ domain.RequestFilter) ([]*domain.FederationRequest, int64, error) {
		return []*domain.FederationRequest{{ID: uuid.New(), Status: "pending"}}, 1, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/federation-requests", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
}

func TestGetRequest_NotFound(t *testing.T) {
	h := newFedHarness()
	h.requestR.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.FederationRequest, error) {
		return nil, fmt.Errorf("federation request not found")
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/federation-requests/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.do(req), http.StatusNotFound)
}

func TestListPartners_Unauthorized(t *testing.T) {
	h := newFedHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/federation-partners", nil)
	testutil.AssertStatus(t, h.do(req), http.StatusUnauthorized)
}

type stubProjects struct{}

func (stubProjects) ProjectName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Stadtfest", nil
}

func TestSubRentalWrites(t *testing.T) {
	valid := func() map[string]any {
		return map[string]any{
			"partner_id": uuid.New(), "item_description": "Traverse 3 m", "quantity": 4, "project_id": uuid.New(),
			"start_date": "2027-03-01", "end_date": "2027-03-03", "total_cost": 12000, "notes": "",
		}
	}
	withStatus := valid()
	withStatus["status"] = "approved"
	id := "/" + uuid.New().String()
	tests := map[string]struct {
		role, method, path string
		body               map[string]any
		want               int
	}{
		"manager creates":              {"manager", http.MethodPost, "", valid(), http.StatusCreated},
		"user cannot create":           {"user", http.MethodPost, "", valid(), http.StatusForbidden},
		"status is not an input":       {"manager", http.MethodPost, "", withStatus, http.StatusBadRequest},
		"viewer cannot change status":  {"viewer", http.MethodPatch, id + "/status", map[string]any{"status": "canceled", "expected_revision": 1}, http.StatusForbidden},
		"manager cancels":              {"manager", http.MethodPatch, id + "/status", map[string]any{"status": "canceled", "note": "", "expected_revision": 1}, http.StatusOK},
		"impossible status transition": {"manager", http.MethodPatch, id + "/status", map[string]any{"status": "returned", "expected_revision": 1}, http.StatusConflict},
		"stale revision":               {"manager", http.MethodPatch, id + "/status", map[string]any{"status": "canceled", "expected_revision": 7}, http.StatusConflict},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h := newFedHarness()
			req := testutil.NewJSONRequest(tt.method, "/api/v1/federation-requests"+tt.path, tt.body)
			req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", tt.role)
			testutil.AssertStatus(t, h.do(req), tt.want)
		})
	}
}
