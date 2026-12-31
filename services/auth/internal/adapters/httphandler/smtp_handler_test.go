package httphandler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

type smtpStub struct {
	saveCalls int
	tenant    uuid.UUID
}

func (s *smtpStub) LockTest(ctx context.Context, _ uuid.UUID, _ uuid.UUID) (context.Context, func(), error) {
	return ctx, func() {}, nil
}

func (s *smtpStub) ConfigForTenant(_ context.Context, t uuid.UUID) (maildelivery.Config, int64, error) {
	s.tenant = t
	return maildelivery.Config{Host: "smtp.example.test", Port: 587, Password: "never-expose", SenderEmail: "from@example.test", TLSMode: "starttls"}, 1, nil
}
func (s *smtpStub) Save(_ context.Context, t uuid.UUID, c maildelivery.SaveConfig) (maildelivery.PublicConfig, error) {
	s.saveCalls++
	s.tenant = t
	return maildelivery.PublicConfig{Revision: c.ExpectedRevision + 1}, nil
}
func (s *smtpStub) ClaimTest(context.Context, uuid.UUID, uuid.UUID, maildelivery.TestCommand) (maildelivery.TestResult, bool, error) {
	return maildelivery.TestResult{}, false, nil
}
func (s *smtpStub) FinishTest(context.Context, uuid.UUID, uuid.UUID, maildelivery.Outcome) (maildelivery.TestResult, error) {
	panic("unexpected")
}
func smtpRequest(role, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPut, "/api/v1/config/smtp", strings.NewReader(body))
	if role != "" {
		r = r.WithContext(middleware.WithClaims(r.Context(), &middleware.Claims{TenantID: uuid.New(), UserID: uuid.New(), Role: role}))
	}
	return r
}
func TestSMTPHandlerScopeSecretsAndStrictBody(t *testing.T) {
	repo := &smtpStub{}
	h := NewSMTPHandler(application.NewSMTPService(repo, nil), strings.Repeat("s", 32))
	for _, role := range []string{"", "viewer", "user", "manager"} {
		w := httptest.NewRecorder()
		h.Get(w, smtpRequest(role, ""))
		want := 403
		if role == "" {
			want = 401
		}
		if w.Code != want {
			t.Fatalf("role %s=%d", role, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.Get(w, smtpRequest("admin", ""))
	if w.Code != 200 || strings.Contains(w.Body.String(), "never-expose") || !strings.Contains(w.Body.String(), `"password_set":true`) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("public secret leak or cacheable response")
	}
	valid := `{"expected_revision":1,"host":"smtp.example.test","port":587,"username":"","sender_name":"","sender_email":"from@example.test","bcc_email":"","tls_mode":"starttls","password_action":"keep"}`
	for _, body := range []string{strings.Replace(valid, `"port":587`, `"port":null`, 1), strings.Replace(valid, `"port":587`, `"port":587,"port":588`, 1), strings.Replace(valid, `"port":587,`, "", 1), valid + `{}`, strings.Replace(valid, `"port":587`, `"port":587,"unexpected":true`, 1), strings.Replace(valid, `"port":587`, `"port":587.5`, 1)} {
		w = httptest.NewRecorder()
		h.Save(w, smtpRequest("admin", body))
		if w.Code != 400 {
			t.Fatalf("invalid body status%d", w.Code)
		}
	}
	if repo.saveCalls != 0 {
		t.Fatal("invalid body reached repository")
	}
	w = httptest.NewRecorder()
	h.Save(w, smtpRequest("admin", valid))
	if w.Code != 200 || repo.saveCalls != 1 {
		t.Fatal("valid save failed")
	}
}
func TestSMTPInternalRequiresDedicatedCredentialAndPurpose(t *testing.T) {
	repo := &smtpStub{}
	key := strings.Repeat("k", 32)
	h := NewSMTPHandler(application.NewSMTPService(repo, nil), key)
	router := chi.NewRouter()
	router.Get("/internal/v1/tenant-smtp/{tenantID}", h.Internal)
	tenant := uuid.New()
	for _, v := range []struct {
		key, purpose string
		status       int
	}{{"", "", 401}, {key, "recovery", 401}, {"wrong", "notification", 401}, {key, "notification", 200}} {
		r := httptest.NewRequest("GET", "/internal/v1/tenant-smtp/"+tenant.String(), nil)
		r.Header.Set("X-Service-Credential", v.key)
		r.Header.Set("X-Mail-Purpose", v.purpose)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != v.status {
			t.Fatal(w.Code)
		}
		if w.Code == 200 {
			var obj map[string]any
			if json.Unmarshal(w.Body.Bytes(), &obj) != nil || repo.tenant != tenant {
				t.Fatal("scope mismatch")
			}
		} else if strings.Contains(w.Body.String(), "never-expose") {
			t.Fatal("secret disclosed")
		}
	}
}
