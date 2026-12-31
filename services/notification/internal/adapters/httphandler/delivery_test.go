package httphandler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/postgres"
)

type people struct {
	byRole map[string]uuid.UUID
	down   bool
}

func (p *people) Recipients(_ context.Context, _ uuid.UUID, roles []string) ([]uuid.UUID, error) {
	if p.down {
		return nil, errors.New("Auth-Dienst nicht erreichbar")
	}
	users := []uuid.UUID{}
	for _, role := range roles {
		users = append(users, p.byRole[role])
	}
	return users, nil
}

// deliveryHarness arbeitet mit echter Datenbank und echtem Router.
type deliveryHarness struct {
	t       *testing.T
	router  http.Handler
	tenant  uuid.UUID
	people  *people
	service *application.NotificationService
}

func newDeliveryHarness(t *testing.T) *deliveryHarness {
	pool, log := testPool(t), zerolog.Nop()
	if err := database.RunMigrations(context.Background(), pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	h := &deliveryHarness{t: t, tenant: uuid.New(), people: &people{byRole: map[string]uuid.UUID{"admin": uuid.New(), "manager": uuid.New(), "user": uuid.New(), "viewer": uuid.New()}}}
	h.service = application.NewNotificationService(postgres.NewNotificationRepo(pool), log)
	preferences := application.NewPreferenceService(postgres.NewPreferenceRepo(pool), log)
	handler := httphandler.NewNotificationHandler(h.service, log)
	handler.AcceptInternalCalls(testCredential, application.NewDeliveryService(h.service, preferences, h.people))
	noop := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, _ *http.Request) {}
	h.router = httphandler.NewRouter(handler, httphandler.NewPreferenceHandler(preferences, log), httphandler.NewEmailHandler(application.NewEmailService(application.EmailConfig{}, log), log),
		httphandler.NewWSHandler(httphandler.NewWSHub(log), log, nil), health, health, testutil.TestJWTMiddleware(), noop, noop, noop)
	return h
}

func (h *deliveryHarness) send(id uuid.UUID, kind string, user *uuid.UUID) int {
	req := testutil.NewJSONRequest(http.MethodPost, "/internal/v1/notifications", map[string]any{"id": id, "tenant_id": h.tenant, "user_id": user, "type": kind, "title": "Hinweis"})
	req.Header.Set("X-Service-Credential", testCredential)
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w.Code
}

func (h *deliveryHarness) as(role, method, path string, body any) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, testutil.WithAuth(testutil.NewJSONRequest(method, "/api/v1/notification-preferences"+path, body), h.people.byRole[role], h.tenant, "a@test.de", role))
	return w
}

// unread zählt die Hinweise je Rolle.
func (h *deliveryHarness) unread(want map[string]int64) {
	h.t.Helper()
	for role, user := range h.people.byRole {
		if count, err := h.service.UnreadCount(context.Background(), h.tenant, user); err != nil || count != want[role] {
			h.t.Fatalf("%s: %d statt %d (%v)", role, count, want[role], err)
		}
	}
}

func TestDeliveryReachesTheRightRolesOnce(t *testing.T) {
	h := newDeliveryHarness(t)
	id := uuid.New()
	h.people.down = true
	if code := h.send(id, domain.PrefQuoteAnswered, nil); code != http.StatusInternalServerError {
		t.Fatalf("ohne Empfängerliste darf nichts als zugestellt gelten: %d", code)
	}
	h.people.down = false
	for i, want := range []int{http.StatusCreated, http.StatusOK} {
		if code := h.send(id, domain.PrefQuoteAnswered, nil); code != want {
			t.Fatalf("Zustellung %d: %d", i, code)
		}
	}
	h.unread(map[string]int64{"admin": 1, "manager": 1})
	h.send(uuid.New(), domain.PrefInvoicesOverdue, nil)
	h.send(uuid.New(), domain.PrefChecksDue, nil)
	h.unread(map[string]int64{"admin": 3, "manager": 3, "user": 1})

	// Finanzhinweise lassen sich nicht an einzelne Benutzer richten, persönliche nur so.
	user := h.people.byRole["user"]
	if code := h.send(uuid.New(), domain.PrefInvoicesOverdue, &user); code != http.StatusBadRequest {
		t.Fatalf("Finanzhinweis an Benutzer: %d", code)
	}
	if code := h.send(uuid.New(), domain.PrefCrewAssignment, nil); code != http.StatusBadRequest {
		t.Fatalf("persönlicher Hinweis ohne Empfänger: %d", code)
	}
	viewer := h.people.byRole["viewer"]
	if code := h.send(uuid.New(), domain.PrefCrewAssignment, &viewer); code != http.StatusCreated {
		t.Fatalf("Einsatz: %d", code)
	}
	h.unread(map[string]int64{"admin": 3, "manager": 3, "user": 1, "viewer": 1})
}

func TestDeliveryCanBeSwitchedOff(t *testing.T) {
	h := newDeliveryHarness(t)
	off := func(kind string) map[string]any {
		return map[string]any{"type": kind, "channel": "in_app", "enabled": false}
	}
	if w := h.as("manager", http.MethodPut, "", off(domain.PrefChecksDue)); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	h.send(uuid.New(), domain.PrefChecksDue, nil)
	h.unread(map[string]int64{"admin": 1, "user": 1})

	viewer := h.people.byRole["viewer"]
	if w := h.as("viewer", http.MethodPut, "", off(domain.PrefCrewAssignment)); w.Code != http.StatusOK {
		t.Fatalf("Leser ändern ihre eigenen Hinweise: %d", w.Code)
	}
	if code := h.send(uuid.New(), domain.PrefCrewAssignment, &viewer); code != http.StatusOK {
		t.Fatalf("abgeschaltet heißt erledigt, nicht Fehler: %d", code)
	}

	for role, want := range map[string]int{"viewer": 403, "user": 403, "manager": 200, "admin": 200} {
		if w := h.as(role, http.MethodGet, "/company", nil); w.Code != want {
			t.Fatalf("%s: %d", role, w.Code)
		}
		if w := h.as(role, http.MethodPut, "/company", map[string]any{"type": domain.PrefChecksDue, "enabled": false}); w.Code != want {
			t.Fatalf("%s: %d", role, w.Code)
		}
	}
	h.send(uuid.New(), domain.PrefChecksDue, nil)
	h.unread(map[string]int64{"admin": 1, "user": 1})
	if w := h.as("admin", http.MethodPut, "/company", map[string]any{"type": domain.PrefMailPersonal, "enabled": false}); w.Code != http.StatusBadRequest {
		t.Fatalf("nicht für die Firma schaltbar: %d", w.Code)
	}
	h.as("admin", http.MethodPut, "/company", map[string]any{"type": domain.PrefChecksDue, "enabled": true})
	h.send(uuid.New(), domain.PrefChecksDue, nil)
	h.unread(map[string]int64{"admin": 2, "user": 2})
}

func TestPreferencesShowOnlyWhatTheRoleReceives(t *testing.T) {
	h := newDeliveryHarness(t)
	h.as("admin", http.MethodPut, "/company", map[string]any{"type": domain.PrefTaskDue, "enabled": false})
	for role, want := range map[string][2]bool{"viewer": {false, false}, "user": {false, true}, "manager": {true, true}} {
		var answer struct {
			Data []domain.NotificationPreference
		}
		if err := json.Unmarshal(h.as(role, http.MethodGet, "", nil).Body.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		has := func(kind string) bool {
			return slices.ContainsFunc(answer.Data, func(p domain.NotificationPreference) bool { return p.Type == kind })
		}
		if got := [2]bool{has(domain.PrefInvoicesOverdue), has(domain.PrefChecksDue)}; got != want || !has(domain.PrefCrewReminder) {
			t.Fatalf("%s: %v", role, got)
		}
		for _, pref := range answer.Data {
			if pref.CompanyOff != (pref.Type == domain.PrefTaskDue) {
				t.Fatalf("%s: %+v", role, pref)
			}
		}
	}
	if w := h.as("user", http.MethodPut, "", map[string]any{"type": domain.PrefInvoicesOverdue, "channel": "in_app", "enabled": true}); w.Code != http.StatusBadRequest {
		t.Fatalf("Finanzhinweise sind für Benutzer nicht wählbar: %d", w.Code)
	}
}
