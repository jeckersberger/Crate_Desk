package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
)

func TestInternalEmailNeedsTheCredential(t *testing.T) {
	provider, sender := &tenantMailProvider{}, &capturedMail{}
	notifications := httphandler.NewNotificationHandler(nil, zerolog.Nop())
	notifications.AcceptInternalCalls(testCredential, nil)
	pass := func(next http.Handler) http.Handler { return next }
	none := func(http.ResponseWriter, *http.Request) {}
	router := httphandler.NewRouter(notifications, nil, httphandler.NewEmailHandler(application.NewTenantEmailService(provider, sender), zerolog.Nop()), nil, none, none, testutil.TestJWTMiddleware(), pass, pass, pass)
	tenant := uuid.New()
	send := func(credential string, body map[string]any) *httptest.ResponseRecorder {
		req := testutil.NewJSONRequest(http.MethodPost, "/internal/v1/email", body)
		req.Header.Set("X-Service-Credential", credential)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, testutil.WithAuth(req, uuid.New(), tenant, "a@example.test", "admin"))
		return res
	}
	mail := map[string]any{"tenant_id": tenant, "to": "kunde@example.test", "subject": "Eingang", "html_body": "<p>Text</p>"}
	if res := send("wrong", mail); res.Code != http.StatusUnauthorized || sender.calls != 0 {
		t.Fatalf("without credential: %d", res.Code)
	}
	if res := send(testCredential, map[string]any{"to": "kunde@example.test"}); res.Code != http.StatusBadRequest || sender.calls != 0 {
		t.Fatalf("incomplete: %d", res.Code)
	}
	for _, outcome := range []string{"accepted", "failure", "unknown"} {
		sender.outcome = outcome
		if res := send(testCredential, mail); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"`+outcome+`"`) || provider.tenant != tenant {
			t.Fatalf("%s: %d %s", outcome, res.Code, res.Body)
		}
	}
}
