package httphandler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/application"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/domain"
)

type memoryLog struct {
	entries []*domain.AuditLog
	filter  domain.AuditLogFilter
	err     error
}

func (m *memoryLog) Append(_ context.Context, entry *domain.AuditLog) error {
	m.entries = append(m.entries, entry)
	return m.err
}
func (m *memoryLog) GetByID(_ context.Context, id, _ uuid.UUID) (*domain.AuditLog, error) {
	return &domain.AuditLog{ID: id}, m.err
}
func (m *memoryLog) List(_ context.Context, _ uuid.UUID, filter domain.AuditLogFilter) ([]*domain.AuditLog, int64, error) {
	m.filter = filter
	return m.entries, int64(len(m.entries)), m.err
}
func (m *memoryLog) Each(_ context.Context, _ uuid.UUID, filter domain.AuditLogFilter, _ bool, visit func(*domain.AuditLog) error) error {
	m.filter = filter
	for _, entry := range m.entries {
		if err := visit(entry); err != nil {
			return err
		}
	}
	return m.err
}

type noPolicies struct{ domain.AuditPolicyRepository }

func serve(repo *memoryLog, role, method, path string, body any) *httptest.ResponseRecorder {
	logger := zerolog.Nop()
	pass := func(next http.Handler) http.Handler { return next }
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	router := httphandler.NewRouter(httphandler.NewAuditLogHandler(application.NewAuditLogService(repo, logger), logger),
		httphandler.NewAuditPolicyHandler(application.NewAuditPolicyService(noPolicies{}, logger), logger), ok, ok, testutil.TestJWTMiddleware(), pass, pass, pass)
	request := testutil.NewJSONRequest(method, path, body)
	if role != "" {
		request = testutil.WithAuth(request, uuid.New(), uuid.New(), "a@example.invalid", role)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestReadingNeedsAdminOrManager(t *testing.T) {
	for _, path := range []string{"", "/verify", "/export", "/" + uuid.NewString()} {
		for role, want := range map[string]int{"": 401, "viewer": 403, "user": 403, "manager": 200, "admin": 200} {
			if got := serve(&memoryLog{}, role, http.MethodGet, "/api/v1/audit-logs"+path, nil); got.Code != want {
				t.Errorf("%q as %q: got %d, want %d", path, role, got.Code, want)
			}
		}
	}
}

func TestAppendTakesTheUserFromTheToken(t *testing.T) {
	repo := &memoryLog{}
	event := map[string]any{"id": uuid.NewString(), "action": "create", "entity_type": "project", "user_id": uuid.Nil.String(), "tenant_id": uuid.Nil.String()}
	if got := serve(repo, "user", http.MethodPost, "/internal/v1/audit-events", event); got.Code != http.StatusNoContent {
		t.Fatalf("got %d: %s", got.Code, got.Body)
	}
	if entry := repo.entries[0]; *entry.UserID == uuid.Nil || entry.TenantID == uuid.Nil {
		t.Fatal("identity was taken from the body")
	}
	event["action"] = "anything"
	if got := serve(repo, "user", http.MethodPost, "/internal/v1/audit-events", event); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown action: got %d", got.Code)
	}
	if got := serve(repo, "", http.MethodPost, "/internal/v1/audit-events", event); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: got %d", got.Code)
	}
	if got := serve(repo, "admin", http.MethodPost, "/api/v1/audit-logs", event); got.Code != http.StatusMethodNotAllowed {
		t.Fatalf("the public API must stay read-only: got %d", got.Code)
	}
}

func TestListPassesFiltersAndRejectsInvalidOnes(t *testing.T) {
	repo := &memoryLog{}
	user := uuid.New()
	serve(repo, "admin", http.MethodGet, "/api/v1/audit-logs?action=update&entity_type=invoice&user_id="+user.String()+"&from=2026-03-01T00:00:00%2B01:00&page=2&per_page=50", nil)
	if f := repo.filter; f.Action != "update" || f.EntityType != "invoice" || f.UserID == nil || *f.UserID != user || f.From.UTC().Hour() != 23 || f.Page != 2 || f.PerPage != 50 {
		t.Fatalf("unexpected filter %+v", f)
	}
	for _, query := range []string{"entity_id=1", "from=2026-03-01"} {
		if got := serve(repo, "admin", http.MethodGet, "/api/v1/audit-logs?"+query, nil); got.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d", query, got.Code)
		}
	}
}

func TestFailedExportIsNotAFile(t *testing.T) {
	got := serve(&memoryLog{err: errors.New("connection lost")}, "admin", http.MethodGet, "/api/v1/audit-logs/export", nil)
	if got.Code != http.StatusInternalServerError || got.Header().Get("Content-Disposition") != "" {
		t.Fatalf("got %d %v", got.Code, got.Header())
	}
}
