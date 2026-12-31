package httphandler

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

type backupManagerStub struct {
	created bool
}

func (s *backupManagerStub) Create(context.Context) (application.BackupEntry, error) {
	s.created = true
	return application.BackupEntry{Filename: "cratedesk_20261004_163015123.sql.gz", Size: 2048, CreatedAt: time.Now()}, nil
}
func (*backupManagerStub) List(context.Context) ([]application.BackupEntry, error) {
	return []application.BackupEntry{}, nil
}
func (*backupManagerStub) Open(context.Context, string) (application.BackupFile, error) {
	return application.BackupFile{Entry: application.BackupEntry{Filename: "cratedesk_20261004_163015123.sql.gz", Size: 4}, Reader: io.NopCloser(bytes.NewReader([]byte("data")))}, nil
}
func (*backupManagerStub) Delete(context.Context, string) error { return nil }
func (*backupManagerStub) Import(context.Context, io.Reader) (application.BackupEntry, error) {
	return application.BackupEntry{}, nil
}

func TestBackupCreateRequiresAdmin(t *testing.T) {
	manager := &backupManagerStub{}
	handler := NewBackupHandler(manager, scheduleStub{})

	for _, test := range []struct {
		name   string
		role   string
		status int
	}{
		{name: "missing claims", status: http.StatusUnauthorized},
		{name: "ordinary user", role: "user", status: http.StatusForbidden},
		{name: "administrator", role: "admin", status: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/system/backup", nil)
			if test.role != "" {
				claims := &middleware.Claims{UserID: uuid.New(), TenantID: uuid.New(), Role: test.role}
				request = request.WithContext(middleware.WithClaims(request.Context(), claims))
			}
			response := httptest.NewRecorder()
			handler.Create(response, request)
			if response.Code != test.status {
				t.Fatalf("expected %d, got %d", test.status, response.Code)
			}
		})
	}
	if !manager.created {
		t.Fatal("admin request did not create a backup")
	}
}

type scheduleStub struct{}

func (scheduleStub) Status() application.BackupScheduleStatus {
	return application.BackupScheduleStatus{Enabled: true, DailyTime: "02:30", Timezone: "Europe/Berlin"}
}

func TestBackupScheduleRequiresAdmin(t *testing.T) {
	handler := NewBackupHandler(&backupManagerStub{}, scheduleStub{})
	for role, status := range map[string]int{"manager": http.StatusForbidden, "admin": http.StatusOK} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/system/backups/schedule", nil)
		claims := &middleware.Claims{UserID: uuid.New(), TenantID: uuid.New(), Role: role}
		response := httptest.NewRecorder()
		handler.Schedule(response, request.WithContext(middleware.WithClaims(request.Context(), claims)))
		if response.Code != status {
			t.Errorf("%s: expected %d, got %d", role, status, response.Code)
		}
	}
}
