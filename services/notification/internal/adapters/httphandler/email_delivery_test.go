package httphandler_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/rs/zerolog"
)

type tenantMailProvider struct{ tenant uuid.UUID }

func (p *tenantMailProvider) ConfigForTenant(_ context.Context, id uuid.UUID) (maildelivery.Config, int64, error) {
	p.tenant = id
	return maildelivery.Config{Host: "smtp.example.test", Port: 587, TLSMode: "starttls", SenderEmail: id.String() + "@example.test"}, 1, nil
}

type capturedMail struct {
	config  maildelivery.Config
	message maildelivery.Message
	calls   int
	outcome string
}

func (s *capturedMail) Send(_ context.Context, c maildelivery.Config, m maildelivery.Message) maildelivery.Outcome {
	s.calls++
	s.config = c
	s.message = m
	if _, _, e := maildelivery.BuildMessage(c, m); e != nil {
		return maildelivery.Outcome{Status: "failure", Code: "invalid_message"}
	}
	status := s.outcome
	if status == "" {
		status = "accepted"
	}
	return maildelivery.Outcome{Status: status, Code: "capture"}
}
func TestEmailTenantConfigurationAttachmentsAndLimits(t *testing.T) {
	provider := &tenantMailProvider{}
	sender := &capturedMail{}
	handler := httphandler.NewEmailHandler(application.NewTenantEmailService(provider, sender), zerolog.Nop())
	tenant := uuid.New()
	noop := func(next http.Handler) http.Handler { return next }
	role := "user"
	jwt := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(middleware.WithClaims(r.Context(), &middleware.Claims{TenantID: tenant, UserID: uuid.New(), Role: role})))
		})
	}
	router := httphandler.NewRouter(nil, nil, handler, nil, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, jwt, noop, noop, noop)
	pdf := bytes.Repeat([]byte("PDF"), 400000)
	body := map[string]any{"to": "recipient@example.test", "subject": "Invoice", "html_body": "<p>Invoice</p>", "attachments": []map[string]string{{"filename": "invoice.pdf", "mime_type": "application/pdf", "data": base64.StdEncoding.EncodeToString(pdf)}}}
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/email/send", bytes.NewReader(raw)))
	if w.Code != 403 || sender.calls != 0 {
		t.Fatalf("Mitarbeitende dürfen keine Geschäftspost senden: %d", w.Code)
	}
	role = "manager"
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/email/send", bytes.NewReader(raw)))
	if w.Code != 200 || sender.calls != 1 || provider.tenant != tenant || sender.config.SenderEmail != tenant.String()+"@example.test" || len(sender.message.Attachments) != 1 || !bytes.Equal(sender.message.Attachments[0].Data, pdf) {
		t.Fatalf("tenant/attachment delivery failed status%d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"status":"accepted"`) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("dishonest/cacheable outcome")
	}
	sender.outcome = "unknown"
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/email/send", bytes.NewReader(raw)))
	if w.Code != 502 || strings.Contains(w.Body.String(), `"status":"accepted"`) {
		t.Fatal("unknown reported sent")
	}
	body["attachments"] = []map[string]string{{"filename": "x", "mime_type": "application/pdf", "data": "!not-base64"}}
	raw, _ = json.Marshal(body)
	before := sender.calls
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/email/send", bytes.NewReader(raw)))
	if w.Code != 400 || sender.calls != before {
		t.Fatal("bad attachment reached sender")
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/email/send", strings.NewReader(`{"html_body":"`+strings.Repeat("x", 19<<20)+`"}`)))
	if w.Code != 413 {
		t.Fatalf("oversize=%d", w.Code)
	}
}
