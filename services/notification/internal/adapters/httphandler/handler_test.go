package httphandler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// ---------------------------------------------------------------------------
// Test harness
// ---------------------------------------------------------------------------

type notifHarness struct {
	router    http.Handler
	handler   *httphandler.NotificationHandler
	service   *application.NotificationService
	delivery  *application.DeliveryService
	notifRepo *mockNotificationRepo
	prefRepo  *mockPreferenceRepo
	userID    uuid.UUID
	tenantID  uuid.UUID
}

func newNotifHarness() *notifHarness {
	notifRepo := &mockNotificationRepo{}
	prefRepo := &mockPreferenceRepo{}
	logger := zerolog.Nop()

	notifSvc := application.NewNotificationService(notifRepo, logger)
	prefSvc := application.NewPreferenceService(prefRepo, logger)
	emailCfg := application.EmailConfig{}
	emailSvc := application.NewEmailService(emailCfg, logger)

	notifHandler := httphandler.NewNotificationHandler(notifSvc, logger)
	prefHandler := httphandler.NewPreferenceHandler(prefSvc, logger)
	emailHandler := httphandler.NewEmailHandler(emailSvc, logger)

	hub := httphandler.NewWSHub(logger)
	go hub.Run()
	notifSvc.OnCreated(hub.BroadcastToUser)
	wsHandler := httphandler.NewWSHandler(hub, logger, []string{"*"})

	noop := func(next http.Handler) http.Handler { return next }
	healthFn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	router := httphandler.NewRouter(
		notifHandler,
		prefHandler,
		emailHandler,
		wsHandler,
		healthFn, healthFn,
		testutil.TestJWTMiddleware(),
		noop, noop, noop,
	)

	uid := uuid.New()
	tid := uuid.New()
	return &notifHarness{
		router:    router,
		handler:   notifHandler,
		service:   notifSvc,
		delivery:  application.NewDeliveryService(notifSvc, prefSvc, nil),
		notifRepo: notifRepo,
		prefRepo:  prefRepo,
		userID:    uid,
		tenantID:  tid,
	}
}

func (h *notifHarness) doRequest(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// ---------------------------------------------------------------------------
// GET /api/v1/notifications
// ---------------------------------------------------------------------------

func TestListNotifications_OK(t *testing.T) {
	h := newNotifHarness()
	h.notifRepo.listFn = func(_ context.Context, _, _ uuid.UUID, _ domain.NotificationFilter) ([]*domain.Notification, int64, error) {
		return []*domain.Notification{
			{ID: uuid.New(), Title: "Equipment overdue", Type: "warning"},
		}, 1, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/notifications", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Equipment overdue")
}

func TestListNotifications_Unauthorized(t *testing.T) {
	h := newNotifHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/notifications", nil)
	w := h.doRequest(req)
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}

// ---------------------------------------------------------------------------
// GET /api/v1/notifications/unread-count
// ---------------------------------------------------------------------------

func TestUnreadCount_OK(t *testing.T) {
	h := newNotifHarness()
	h.notifRepo.unreadCountFn = func(_ context.Context, _, _ uuid.UUID) (int64, error) {
		return 7, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/notifications/unread-count", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "7")
}

// ---------------------------------------------------------------------------
// POST /api/v1/notifications — Create
// ---------------------------------------------------------------------------

func TestCreateNotification_OK(t *testing.T) {
	h := newNotifHarness()
	body := map[string]interface{}{
		"user_id": h.userID.String(),
		"type":    "info",
		"title":   "New project assigned",
		"message": "Project XYZ was assigned to you",
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/notifications", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusCreated)
	testutil.AssertBodyContains(t, w, "New project assigned")
}

func TestCreateNotification_OnlyManagersAndServices(t *testing.T) {
	credential := strings.Repeat("k", 32)
	for name, tt := range map[string]struct {
		role, configured, sent string
		want                   int
	}{
		"manager":                    {role: "manager", want: http.StatusCreated},
		"user":                       {role: "user", want: http.StatusForbidden},
		"viewer":                     {role: "viewer", want: http.StatusForbidden},
		"user with wrong credential": {"user", credential, "falsch", http.StatusForbidden},
		"nothing configured":         {"user", "", "", http.StatusForbidden},
		"credential too short":       {"user", "kurz", "kurz", http.StatusForbidden},
		"service acting for a user":  {"user", credential, credential, http.StatusCreated},
	} {
		t.Run(name, func(t *testing.T) {
			h := newNotifHarness()
			var stored *domain.Notification
			h.notifRepo.createFn = func(_ context.Context, n *domain.Notification) error { stored = n; return nil }
			h.handler.AcceptInternalCalls(tt.configured, h.delivery)

			req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/notifications", map[string]any{
				"user_id": uuid.New().String(), "tenant_id": uuid.New().String(), "type": "info", "title": "Hinweis",
			})
			req.Header.Set("X-Service-Credential", tt.sent)
			w := h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", tt.role))

			testutil.AssertStatus(t, w, tt.want)
			if created := tt.want == http.StatusCreated; created != (stored != nil) || created && stored.TenantID != h.tenantID {
				t.Fatalf("stored notification: %+v", stored)
			}
		})
	}
}

func TestMarkAsRead_Viewer(t *testing.T) {
	h := newNotifHarness()
	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/notifications/"+uuid.New().String()+"/read", nil)
	testutil.AssertStatus(t, h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "viewer")), http.StatusNoContent)
}

func TestCreateNotification_MissingTitle(t *testing.T) {
	h := newNotifHarness()
	body := map[string]interface{}{
		"user_id": h.userID.String(),
		"type":    "info",
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/notifications", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusBadRequest)
}

// ---------------------------------------------------------------------------
// PATCH /api/v1/notifications/{id}/read — MarkAsRead
// ---------------------------------------------------------------------------

func TestMarkAsRead_OK(t *testing.T) {
	h := newNotifHarness()

	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/notifications/"+uuid.New().String()+"/read", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNoContent)
}

func TestMarkAsRead_NotFound(t *testing.T) {
	h := newNotifHarness()
	h.notifRepo.markAsReadFn = func(_ context.Context, _, _, _ uuid.UUID) error {
		return fmt.Errorf("notification not found")
	}

	req := testutil.NewJSONRequest(http.MethodPatch, "/api/v1/notifications/"+uuid.New().String()+"/read", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// POST /api/v1/notifications/mark-all-read
// ---------------------------------------------------------------------------

func TestMarkAllRead_OK(t *testing.T) {
	h := newNotifHarness()
	h.notifRepo.markAllReadFn = func(_ context.Context, _, _ uuid.UUID) (int64, error) {
		return 5, nil
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/notifications/mark-all-read", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "5")
}

// ---------------------------------------------------------------------------
// GET /api/v1/notification-preferences
// ---------------------------------------------------------------------------

func TestListPreferences_OK(t *testing.T) {
	h := newNotifHarness()
	h.prefRepo.listFn = func(_ context.Context, _, _ uuid.UUID) ([]*domain.NotificationPreference, error) {
		return []*domain.NotificationPreference{
			{ID: uuid.New(), Channel: "email", Type: domain.PrefMailSyncFailed, Enabled: true, RecipientEmail: "a@example.test"},
		}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/notification-preferences", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, `"channel":"email","type":"mail_sync_failed","enabled":true,"recipient_email":"a@example.test"`)
	testutil.AssertBodyContains(t, w, domain.PrefMailPersonal)
}

// ---------------------------------------------------------------------------
// PUT /api/v1/notification-preferences
// ---------------------------------------------------------------------------

func TestUpdatePreference_OK(t *testing.T) {
	h := newNotifHarness()
	body := map[string]interface{}{
		"channel": "email",
		"type":    domain.PrefMailSyncFailed,
		"enabled": true,
	}
	h.prefRepo.upsertFn = func(_ context.Context, pref *domain.NotificationPreference) error {
		if pref.UserID != h.userID || pref.TenantID != h.tenantID || pref.RecipientEmail != "a@example.test" {
			t.Errorf("preference not bound to the signed-in user: %+v", pref)
		}
		return nil
	}

	req := testutil.NewJSONRequest(http.MethodPut, "/api/v1/notification-preferences", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@example.test", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)

	body["type"] = "invoice_overdue" // Nothing produces this event.
	req = testutil.NewJSONRequest(http.MethodPut, "/api/v1/notification-preferences", body)
	testutil.AssertStatus(t, h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@example.test", "admin")), http.StatusBadRequest)
}

// ---------------------------------------------------------------------------
// GET /api/v1/email/status
// ---------------------------------------------------------------------------

func TestEmailStatus_OK(t *testing.T) {
	h := newNotifHarness()

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/email/status", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "configured")
}
