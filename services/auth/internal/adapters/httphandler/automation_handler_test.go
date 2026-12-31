package httphandler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type automationStub struct {
	tenant uuid.UUID
	roles  []string
}

func (s *automationStub) Recipients(_ context.Context, tenant uuid.UUID, roles []string) ([]uuid.UUID, error) {
	s.tenant, s.roles = tenant, roles
	return []uuid.UUID{tenant}, nil
}

func (s *automationStub) ActiveTenants(context.Context) ([]uuid.UUID, error) {
	return []uuid.UUID{s.tenant}, nil
}

func TestAutomationNeedsTheCredentialAndIssuesReadOnlyTokens(t *testing.T) {
	credential, tenant := strings.Repeat("s", 32), uuid.New()
	repo := &automationStub{tenant: tenant}
	auth := application.NewAuthService(nil, nil, nil, nil, testutil.TestPrivateKey, testutil.TestPublicKey, time.Hour, time.Hour, zerolog.Nop())
	call := func(configured, given, method, path string) *httptest.ResponseRecorder {
		r := chi.NewRouter()
		r.Route("/internal/v1/automation", NewAutomationHandler(application.NewAutomationService(repo, auth), configured).routes)
		req := httptest.NewRequest(method, "/internal/v1/automation"+path, nil)
		req.Header.Set("X-Service-Credential", given)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	recipients := "/tenants/" + tenant.String() + "/recipients?roles="
	for _, c := range []struct {
		configured, given, method, path string
		want                            int
	}{
		{"", "", http.MethodPost, "/read-tokens", 401},
		{credential, "", http.MethodPost, "/read-tokens", 401},
		{credential, credential + "x", http.MethodGet, recipients + "admin", 401},
		{credential, credential, http.MethodGet, recipients, 400},
		{credential, credential, http.MethodGet, recipients + "admin,root", 400},
		{credential, credential, http.MethodGet, recipients + "admin,manager", 200},
	} {
		if w := call(c.configured, c.given, c.method, c.path); w.Code != c.want {
			t.Fatalf("%+v: %d %s", c, w.Code, w.Body)
		}
	}
	if repo.tenant != tenant || len(repo.roles) != 2 {
		t.Fatalf("%+v", repo)
	}
	w := call(credential, credential, http.MethodPost, "/read-tokens")
	var answer struct{ Data []domain.TenantToken }
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != 200 || len(answer.Data) != 1 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, err)
	}
	claims, err := middleware.ParseAccessToken(answer.Data[0].AccessToken, testutil.TestPublicKey)
	if err != nil || claims.Role != "viewer" || claims.TenantID != tenant || time.Until(claims.ExpiresAt.Time) > 6*time.Minute {
		t.Fatalf("%+v %v", claims, err)
	}
}
