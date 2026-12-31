package httphandler_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/postgres"
)

const testCredential = "test-only-credential-with-32-chars!!"

func TestInternalNotification_NeedsCredentialAndIsStoredOnce(t *testing.T) {
	h := newNotifHarness()
	pushed := 0
	h.service.OnCreated(func(_, _ uuid.UUID, _ *domain.Notification) { pushed++ })
	id, tenant, user := uuid.New(), uuid.New(), uuid.New()
	send := func(credential, title string) int {
		req := testutil.NewJSONRequest(http.MethodPost, "/internal/v1/notifications", map[string]any{
			"id": id, "tenant_id": tenant, "user_id": user, "type": "task_due", "title": title, "reference_type": "project_task",
		})
		req.Header.Set("X-Service-Credential", credential)
		// The role of a signed-in user does not replace the credential.
		return h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@test.de", "admin")).Code
	}
	if code := send("", "Fällig"); code != http.StatusUnauthorized {
		t.Fatalf("no credential configured: %d", code)
	}
	h.handler.AcceptInternalCalls(testCredential, h.delivery)
	for _, step := range []struct {
		credential, title string
		want              int
	}{{"", "Fällig", 401}, {"wrong", "Fällig", 401}, {testCredential, "", 400}, {testCredential, "Fällig", 201}, {testCredential, "Fällig", 200}} {
		if code := send(step.credential, step.title); code != step.want {
			t.Fatalf("%+v: got %d", step, code)
		}
	}
	if stored := h.notifRepo.once[id]; len(h.notifRepo.once) != 1 || stored.TenantID != tenant || stored.UserID != user || pushed != 1 {
		t.Fatalf("stored %+v, pushed %d", h.notifRepo.once, pushed)
	}
}

func TestCreateOnce_Database(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	service := application.NewNotificationService(postgres.NewNotificationRepo(pool), zerolog.Nop())
	id, tenant, user := uuid.New(), uuid.New(), uuid.New()
	req := application.CreateNotificationRequest{UserID: user, Type: "task_due", Title: "Fällig"}
	for i, want := range []bool{true, false} {
		if created, err := service.CreateOnce(ctx, tenant, id, req); err != nil || created != want {
			t.Fatalf("delivery %d: %v %v", i, created, err)
		}
	}
	if count, err := service.UnreadCount(ctx, tenant, user); err != nil || count != 1 {
		t.Fatalf("unread: %d %v", count, err)
	}
}
