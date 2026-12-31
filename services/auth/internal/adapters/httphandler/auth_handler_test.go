package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// testHarness holds all mock repos and the wired-up router for handler tests.
type testHarness struct {
	router      *chi.Mux
	userRepo    *mockUserRepo
	sessionRepo *mockSessionRepo
	tenantRepo  *mockTenantRepo
	qrRepo      *mockQRLoginRepo
	resetRepo   *mockPasswordResetRepo
	configRepo  *mockConfigRepo
	setupRepo   *mockSetupRepo
	setup       *application.SetupService
	twoFactor   *mockTwoFactorRepo
	users       *application.UserService
	tenantID    uuid.UUID
	adminID     uuid.UUID
}

func newTestHarness() *testHarness {
	logger := zerolog.New(os.Stderr).Level(zerolog.Disabled)

	userRepo := newMockUserRepo()
	sessionRepo := newMockSessionRepo()
	tenantRepo := newMockTenantRepo()
	qrRepo := newMockQRLoginRepo()
	resetRepo := newMockPasswordResetRepo()
	configRepo := newMockConfigRepo()
	setupRepo := newMockSetupRepo(tenantRepo, userRepo)

	authService := application.NewAuthService(
		userRepo, sessionRepo, qrRepo, resetRepo,
		testutil.TestPrivateKey, testutil.TestPublicKey,
		1*time.Hour, 30*24*time.Hour, logger,
	)
	configureTestRecovery(authService, userRepo, logger)
	twoFactor := configureTestTwoFactor(authService, userRepo, sessionRepo, qrRepo, logger)

	userService := application.NewUserService(userRepo, logger)

	tenantService := application.NewTenantService(tenantRepo, logger)
	configService := application.NewConfigService(configRepo, logger)
	setupService := application.NewSetupService(setupRepo, logger)

	authHandler := httphandler.NewAuthHandler(authService, userService, tenantRepo, logger)
	userHandler := httphandler.NewUserHandler(userService, logger)
	tenantHandler := httphandler.NewTenantHandler(tenantService, logger)
	configHandler := httphandler.NewConfigHandler(configService, logger)
	setupHandler := httphandler.NewSetupHandler(setupService, authService, logger)

	healthHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	})

	noopMiddleware := func(next http.Handler) http.Handler { return next }

	router := httphandler.NewRouter(
		authHandler, userHandler, tenantHandler, setupHandler, configHandler,
		healthHandler, healthHandler,
		testutil.TestJWTMiddleware(),
		noopMiddleware, // CORS
		noopMiddleware, // Rate limit
		noopMiddleware, // Recovery
		noopMiddleware, // RequestID
	)

	tenantID := uuid.New()
	adminID := uuid.New()

	return &testHarness{
		router:      router,
		userRepo:    userRepo,
		sessionRepo: sessionRepo,
		tenantRepo:  tenantRepo,
		qrRepo:      qrRepo,
		resetRepo:   resetRepo,
		configRepo:  configRepo,
		setupRepo:   setupRepo,
		setup:       setupService,
		twoFactor:   twoFactor,
		users:       userService,
		tenantID:    tenantID,
		adminID:     adminID,
	}
}

// seedTenant creates a test tenant in the mock repo.
func (h *testHarness) seedTenant(slug string) {
	h.tenantRepo.tenants[h.tenantID] = &domain.Tenant{
		ID:       h.tenantID,
		Name:     "Test Tenant",
		Slug:     slug,
		IsActive: true,
		Currency: "EUR",
	}
}

// seedAdmin creates a test admin user with a hashed password.
func (h *testHarness) seedAdmin(email, password string) {
	hash, _ := application.HashPassword(password)
	h.userRepo.users[h.adminID] = &domain.User{
		ID:           h.adminID,
		TenantID:     h.tenantID,
		Email:        email,
		PasswordHash: hash,
		FirstName:    "Test",
		LastName:     "Admin",
		Role:         domain.RoleAdmin,
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
}

// adminToken returns a valid JWT for the seeded admin user.
func (h *testHarness) adminToken() string {
	return testutil.MakeTestToken(h.adminID, h.tenantID, "admin@test.de", domain.RoleAdmin)
}

// do executes a request against the test router and returns the recorder.
func (h *testHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// --- Login Tests ---

func TestLogin_ValidCredentials(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/login", map[string]any{
		"email":       "admin@test.de",
		"password":    "test1234",
		"tenant_slug": "muster-verleih",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "access_token")
	testutil.AssertBodyContains(t, w, "refresh_token")
}

func TestLogin_WrongPassword(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/login", map[string]any{
		"email":       "admin@test.de",
		"password":    "wrongpassword",
		"tenant_slug": "muster-verleih",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
	testutil.AssertBodyContains(t, w, "INVALID_CREDENTIALS")
}

func TestLogin_MissingFields(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/login", map[string]any{
		"email": "admin@test.de",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestLogin_EmptyBody(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/login", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestLogin_UnknownTenant(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/login", map[string]any{
		"email":       "admin@test.de",
		"password":    "test1234",
		"tenant_slug": "nonexistent",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestLogin_UserNotFound(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/login", map[string]any{
		"email":       "nobody@test.de",
		"password":    "test1234",
		"tenant_slug": "muster-verleih",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Refresh Tests ---

func TestRefresh_MissingToken(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/refresh", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// --- Logout Tests ---

func TestLogout_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/logout", map[string]any{
		"refresh_token": "some-token",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	// Logout should succeed (even if token is not found — no error exposed)
	testutil.AssertStatus(t, w, 204)
}

func TestLogout_WithoutAccessToken(t *testing.T) {
	h := newTestHarness()

	// The refresh token is the credential; an unknown one reveals nothing.
	req := testutil.NewJSONRequest("POST", "/api/v1/auth/logout", map[string]any{"refresh_token": "unknown"})
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

// --- Me Tests ---

func TestMe_Authenticated(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("GET", "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "admin@test.de")
}

func TestMe_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/auth/me", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- UpdateProfile Tests ---

func TestUpdateProfile_Success(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("PUT", "/api/v1/auth/profile", map[string]any{
		"first_name": "Updated",
		"last_name":  "Name",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Updated")
}

func TestUpdateProfile_Language(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")
	put := func(language string) int {
		req := testutil.NewJSONRequest("PUT", "/api/v1/auth/profile", map[string]any{"language": language})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		return h.do(req).Code
	}
	if put("en") != 200 || put("../x") != 400 || put("English") != 400 {
		t.Fatal("only short language codes may be stored")
	}
	req := testutil.NewJSONRequest("GET", "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, `"language":"en"`)
	testutil.AssertBodyContains(t, w, `"email":"admin@test.de"`)
}

func TestUpdateProfile_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/auth/profile", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- ChangePassword Tests ---

func TestChangePassword_MissingFields(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("PUT", "/api/v1/auth/password", map[string]any{
		"old_password": "test1234",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestChangePassword_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("PUT", "/api/v1/auth/password", map[string]any{
		"old_password": "old",
		"new_password": "new12345",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- ForgotPassword Tests ---

func TestForgotPassword_ReturnsOKAlways(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")

	// Even for non-existent emails, should return 200 (prevent enumeration)
	req := testutil.NewJSONRequest("POST", "/api/v1/auth/forgot-password", map[string]any{
		"email":       "nobody@test.de",
		"tenant_slug": "muster-verleih",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestForgotPassword_MissingEmail(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/forgot-password", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// --- ResetPassword Tests ---

func TestResetPassword_MissingFields(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/reset-password", map[string]any{
		"token": "some-token",
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestResetPassword_EmptyBody(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/reset-password", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// --- QR Login Tests ---

func TestQRLogin_MissingToken(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/qr-login", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestQRLogin_InvalidToken(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/qr-login", map[string]any{
		"qr_token": "invalid-token",
	})
	w := h.do(req)

	// Should fail because token doesn't exist
	if w.Code != 401 && w.Code != 404 {
		t.Errorf("expected 401 or 404, got %d: %s", w.Code, w.Body.String())
	}
}

// --- QR Generate Tests ---

func TestQRGenerate_Authenticated(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/qr-generate", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "token")
	testutil.AssertBodyContains(t, w, "expires_at")
}

func TestQRGenerate_AcceptsEmptyBodyAndCompatibilityRoute(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	for _, path := range []string{"/api/v1/auth/qr-generate", "/api/v1/auth/qr-token"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		w := h.do(req)

		testutil.AssertStatus(t, w, http.StatusOK)
		testutil.AssertBodyContains(t, w, "token")
	}
}

func TestQRStatus_TracksOnlyRequestingUsersToken(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("muster-verleih")
	h.seedAdmin("admin@test.de", "test1234")

	generate := testutil.NewJSONRequest(http.MethodPost, "/api/v1/auth/qr-generate", map[string]any{})
	generate.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(generate), http.StatusOK)

	var token *domain.QRLoginToken
	for _, stored := range h.qrRepo.tokens {
		token = stored
	}
	if token == nil {
		t.Fatal("QR token was not stored")
	}

	status := httptest.NewRequest(http.MethodGet, "/api/v1/auth/qr-status/"+token.Token, nil)
	status.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(status)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, `"status":"pending"`)

	token.Used = true
	status = httptest.NewRequest(http.MethodGet, "/api/v1/auth/qr-status/"+token.Token, nil)
	status.Header.Set("Authorization", "Bearer "+h.adminToken())
	w = h.do(status)
	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, `"status":"redeemed"`)
}

func TestQRGenerate_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/auth/qr-generate", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}

// --- Health Endpoint ---

func TestHealth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/health", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}
