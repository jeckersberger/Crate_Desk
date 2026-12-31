package httphandler_test

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"github.com/rs/zerolog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

type handlerRecoveryStore struct{ domain.RecoveryRepository }
type handlerRecoverySender struct{}

func (handlerRecoverySender) SendRecovery(context.Context, uuid.UUID, maildelivery.Message) maildelivery.Outcome {
	return maildelivery.Outcome{Status: "failure"}
}
func configureTestRecovery(auth *application.AuthService, users domain.UserRepository, log zerolog.Logger) {
	codec, err := maildelivery.NewCodec(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		panic(err)
	}
	service, err := application.NewRecoveryService(users, handlerRecoveryStore{}, codec, handlerRecoverySender{}, "https://fixture.example.invalid", false, log)
	if err != nil {
		panic(err)
	}
	auth.SetRecovery(service)
}

type errorRecoveryTenant struct{ domain.TenantRepository }

func (errorRecoveryTenant) GetBySlug(context.Context, string) (*domain.Tenant, error) {
	return nil, errors.New("database connection contains confidential detail")
}

func TestRecoveryTenantDatabaseFailureReturnsRetryableError(t *testing.T) {
	handler := httphandler.NewAuthHandler(nil, nil, errorRecoveryTenant{}, zerolog.Nop())
	w := httptest.NewRecorder()
	req := testutil.NewJSONRequest("POST", "/api/v1/auth/forgot-password", map[string]any{"email": "fixture@example.invalid", "tenant_slug": "company"})
	handler.ForgotPassword(w, req)
	testutil.AssertStatus(t, w, 503)
	if strings.Contains(w.Body.String(), "confidential") {
		t.Fatal("database detail leaked")
	}
}

func TestRecoveryForgotRejectsMalformedRequests(t *testing.T) {
	for _, body := range []string{
		`{"email":"fixture@example.invalid"}`,
		`{"email":"not-email","tenant_slug":"company"}`,
		`{"email":"Name <fixture@example.invalid>","tenant_slug":"company"}`,
		`{"email":"fixture@example.invalid","tenant_slug":"../company"}`,
		`{"email":"fixture@example.invalid","tenant_slug":"company","redirect":"https://attacker.invalid"}`,
		`{"email":"fixture@example.invalid","tenant_slug":"company"} {}`,
		`{"email":"` + strings.Repeat("a", 4096) + `","tenant_slug":"company"}`,
	} {
		h := newTestHarness()
		req := httptest.NewRequest("POST", "/api/v1/auth/forgot-password", strings.NewReader(body))
		w := h.do(req)
		testutil.AssertStatus(t, w, 400)
	}
}

func TestRecoveryForgotUnknownTenantAndAccountHaveSameResponse(t *testing.T) {
	h := newTestHarness()
	h.seedTenant("fixture-company")
	var response string
	for _, slug := range []string{"fixture-company", "unknown-company"} {
		req := testutil.NewJSONRequest("POST", "/api/v1/auth/forgot-password", map[string]any{"email": "unknown@example.invalid", "tenant_slug": slug})
		w := h.do(req)
		testutil.AssertStatus(t, w, 200)
		if response != "" && response != w.Body.String() {
			t.Fatal("response reveals tenant/account existence")
		}
		response = w.Body.String()
	}
}

func TestRecoveryResetRejectsInvalidTokenAndUnknownFields(t *testing.T) {
	for _, body := range []string{
		`{"token":"invalid","new_password":"fixture-password"}`,
		`{"token":"` + strings.Repeat("gg", 32) + `","new_password":"fixture-password"}`,
		`{"token":"` + strings.Repeat("ab", 32) + `","new_password":"fixture-password","tenant_id":"other"}`,
	} {
		h := newTestHarness()
		w := h.do(httptest.NewRequest("POST", "/api/v1/auth/reset-password", strings.NewReader(body)))
		testutil.AssertStatus(t, w, 400)
	}
}
