package httphandler_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type memoryLogos struct {
	byTenant map[uuid.UUID]*domain.TenantLogo
	active   int
}

func (m *memoryLogos) Get(_ context.Context, tenantID uuid.UUID) (*domain.TenantLogo, error) {
	return m.byTenant[tenantID], nil
}

func (m *memoryLogos) GetSole(context.Context) (*domain.TenantLogo, error) {
	if m.active == 1 {
		for _, logo := range m.byTenant {
			return logo, nil
		}
	}
	return nil, nil
}

func (m *memoryLogos) Save(_ context.Context, tenantID uuid.UUID, logo *domain.TenantLogo) error {
	logo.UpdatedAt = time.Now()
	m.byTenant[tenantID] = logo
	return nil
}

func (m *memoryLogos) Delete(_ context.Context, tenantID uuid.UUID) error {
	delete(m.byTenant, tenantID)
	return nil
}

func logoRouter() (http.Handler, *memoryLogos) {
	repo := &memoryLogos{byTenant: map[uuid.UUID]*domain.TenantLogo{}, active: 1}
	logger := zerolog.Nop()
	noop := func(next http.Handler) http.Handler { return next }
	health := func(http.ResponseWriter, *http.Request) {}
	return httphandler.NewRouter(&httphandler.AuthHandler{}, &httphandler.UserHandler{}, &httphandler.TenantHandler{}, &httphandler.SetupHandler{}, &httphandler.ConfigHandler{},
		health, health, testutil.TestJWTMiddleware(), noop, noop, noop, noop,
		httphandler.RouterOptions{Logo: httphandler.NewLogoHandler(application.NewLogoService(repo, logger), logger)}), repo
}

func logoCall(router http.Handler, method, path, role string, tenant uuid.UUID, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	if role != "" {
		request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "a@example.test", role))
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func samplePNG(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

const currentLogo, publicLogo = "/api/v1/tenants/current/logo", "/api/v1/auth/branding/logo"

func TestLogoUploadServesSafeHeadersPerTenant(t *testing.T) {
	router, _ := logoRouter()
	mine, other := uuid.New(), uuid.New()
	testutil.AssertStatus(t, logoCall(router, "GET", currentLogo, "viewer", mine, nil), 204)
	testutil.AssertStatus(t, logoCall(router, "PUT", currentLogo, "manager", mine, samplePNG(t)), 200)

	got := logoCall(router, "GET", currentLogo, "viewer", mine, nil)
	testutil.AssertStatus(t, got, 200)
	if got.Header().Get("Content-Type") != "image/png" || got.Header().Get("X-Content-Type-Options") != "nosniff" || got.Header().Get("ETag") == "" {
		t.Fatalf("headers %v", got.Header())
	}
	testutil.AssertStatus(t, logoCall(router, "GET", currentLogo, "admin", other, nil), 204)
	testutil.AssertStatus(t, logoCall(router, "DELETE", currentLogo, "admin", other, nil), 204)
	testutil.AssertStatus(t, logoCall(router, "GET", currentLogo, "viewer", mine, nil), 200)
	testutil.AssertStatus(t, logoCall(router, "DELETE", currentLogo, "admin", mine, nil), 204)
	testutil.AssertStatus(t, logoCall(router, "GET", currentLogo, "viewer", mine, nil), 204)
}

func TestLogoNeedsManagerAndValidImage(t *testing.T) {
	router, repo := logoRouter()
	tenant := uuid.New()
	for role, status := range map[string]int{"": 401, "viewer": 403, "user": 403} {
		testutil.AssertStatus(t, logoCall(router, "PUT", currentLogo, role, tenant, samplePNG(t)), status)
		testutil.AssertStatus(t, logoCall(router, "DELETE", currentLogo, role, tenant, nil), status)
	}
	testutil.AssertStatus(t, logoCall(router, "GET", currentLogo, "", tenant, nil), 401)
	testutil.AssertStatus(t, logoCall(router, "PUT", currentLogo, "admin", tenant, []byte("<svg/>")), 400)
	testutil.AssertStatus(t, logoCall(router, "PUT", currentLogo, "admin", tenant, make([]byte, 3<<20)), 413)
	if len(repo.byTenant) != 0 {
		t.Fatal("rejected upload was stored")
	}
}

func TestPublicLogoOnlyForSingleCompany(t *testing.T) {
	router, repo := logoRouter()
	testutil.AssertStatus(t, logoCall(router, "GET", publicLogo, "", uuid.Nil, nil), 204)
	testutil.AssertStatus(t, logoCall(router, "PUT", currentLogo, "admin", uuid.New(), samplePNG(t)), 200)
	testutil.AssertStatus(t, logoCall(router, "GET", publicLogo, "", uuid.Nil, nil), 200)
	repo.active = 2
	testutil.AssertStatus(t, logoCall(router, "GET", publicLogo, "", uuid.Nil, nil), 204)
}
