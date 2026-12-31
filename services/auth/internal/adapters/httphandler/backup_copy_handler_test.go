package httphandler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

type copyStoreStub struct{}

func (copyStoreStub) Load(context.Context) (application.BackupCopySettings, application.BackupCopyResult, error) {
	return application.BackupCopySettings{Kind: "webdav", URL: "https://nas.example.test/dav", Username: "sicherung", Password: "geheim-speicher", Passphrase: "geheim-schluessel"}, application.BackupCopyResult{}, nil
}
func (copyStoreStub) SaveSettings(context.Context, application.BackupCopySettings) error { return nil }
func (copyStoreStub) SaveResult(context.Context, application.BackupCopyResult) error     { return nil }
func (copyStoreStub) Folder() (bool, bool)                                               { return false, false }
func (copyStoreStub) Open(application.BackupCopySettings) (application.BackupTarget, error) {
	return nil, application.CopyUnreachable
}
func (copyStoreStub) Encrypt(string, int64, io.Reader) (io.ReadCloser, int64, error) {
	return nil, 0, nil
}
func (copyStoreStub) Decrypt(string, io.Reader) (io.Reader, error) { return nil, nil }

func TestBackupCopyIsForAdminsAndNeverShowsPasswords(t *testing.T) {
	router := chi.NewRouter()
	NewBackupCopyHandler(application.NewBackupCopier(&backupManagerStub{}, copyStoreStub{}, copyStoreStub{}, zerolog.Nop())).Routes(router)
	call := func(role, method, path string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		claims := &middleware.Claims{UserID: uuid.New(), TenantID: uuid.New(), Role: role}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request.WithContext(middleware.WithClaims(request.Context(), claims)))
		return response
	}

	for path, method := range map[string]string{"/backup-copy": http.MethodPut, "/backup-copy/run": http.MethodPost, "/backup-copy/files": http.MethodGet, "/backup-copy/files/x/fetch": http.MethodPost} {
		if code := call("manager", method, path).Code; code != http.StatusForbidden {
			t.Errorf("%s %s: expected 403 for a manager, got %d", method, path, code)
		}
	}
	if code := call("manager", http.MethodGet, "/backup-copy").Code; code != http.StatusForbidden {
		t.Errorf("status: expected 403 for a manager, got %d", code)
	}

	status := call("admin", http.MethodGet, "/backup-copy")
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"has_password":true`) || !strings.Contains(status.Body.String(), `"encrypted":true`) {
		t.Fatalf("unexpected status: %d %s", status.Code, status.Body)
	}
	if strings.Contains(status.Body.String(), "geheim") {
		t.Fatal("the response contains a stored password")
	}
}
