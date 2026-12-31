package httphandler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type protocolStub struct {
	domain.ScanSessionRepository
	session       *domain.ScanSession
	calls         int
	tenant, actor uuid.UUID
}

func (s *protocolStub) GetByID(context.Context, uuid.UUID, uuid.UUID) (*domain.ScanSession, error) {
	return s.session, nil
}
func (s *protocolStub) End(context.Context, uuid.UUID, uuid.UUID) error { s.calls++; return nil }
func (s *protocolStub) UpdateSignature(context.Context, uuid.UUID, uuid.UUID, string) error {
	s.calls++
	return nil
}
func (s *protocolStub) Finalize(_ context.Context, tenant, actor, id uuid.UUID, c domain.FinalizeSession) (*domain.SessionProtocol, bool, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &domain.SessionProtocol{Session: s.session, Events: []*domain.ScanEvent{}, Photos: []domain.Photo{}}, true, nil
}
func (s *protocolStub) Protocol(context.Context, uuid.UUID, uuid.UUID) (*domain.SessionProtocol, error) {
	return &domain.SessionProtocol{Session: s.session, Events: []*domain.ScanEvent{}, Photos: []domain.Photo{}}, nil
}
func (s *protocolStub) ListSessions(context.Context, uuid.UUID, domain.SessionFilter) ([]domain.SessionSummary, int64, error) {
	s.calls++
	return []domain.SessionSummary{}, 0, nil
}
func protocolRouter(s *protocolStub) *chi.Mux {
	h := NewSessionHandler(application.NewSessionService(s, zerolog.Nop(), ""), zerolog.Nop())
	r := chi.NewRouter()
	r.Use(testutil.TestJWTMiddleware())
	r.Get("/sessions", h.ListSessions)
	r.Get("/sessions/{id}/protocol", h.GetProtocol)
	r.With(middleware.RequireRole("admin", "manager", "user")).Put("/sessions/{id}/end", h.EndSession)
	r.With(middleware.RequireRole("admin", "manager", "user")).Post("/sessions/{id}/signature", h.SaveSignature)
	r.Put("/sessions/{id}/finalize", h.Finalize)
	return r
}
func TestProtocolHTTPRolesTrustedIdentityAndOldActorGuards(t *testing.T) {
	tenant, actor, id, project := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	body := domain.FinalizeSession{SessionType: "checkin", ProjectID: project, EventIDs: []uuid.UUID{uuid.New()}}
	for _, role := range []string{"", "viewer", "user", "manager", "admin"} {
		s := &protocolStub{session: &domain.ScanSession{ID: id, StartedBy: actor, TenantID: tenant}}
		r := testutil.NewJSONRequest("PUT", "/sessions/"+id.String()+"/finalize", body)
		if role != "" {
			r.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "protocol@test.invalid", role))
		}
		r.Header.Set("X-Tenant-ID", uuid.NewString())
		w := httptest.NewRecorder()
		protocolRouter(s).ServeHTTP(w, r)
		want := 201
		if role == "" {
			want = 401
		} else if role == "viewer" {
			want = 403
		}
		if w.Code != want {
			t.Fatalf("role%s status%d want%d: %s", role, w.Code, want, w.Body.String())
		}
		if want == 201 && (s.calls != 1 || s.tenant != tenant || s.actor != actor) {
			t.Fatal("untrusted actor/tenant reached repo")
		}
		if want != 201 && s.calls != 0 {
			t.Fatal("unauthorized finalize reached repo")
		}
	}
	signature := base64.StdEncoding.EncodeToString(photoPNG(t))
	for _, route := range []struct {
		method, path string
		body         any
	}{{"PUT", "end", nil}, {"POST", "signature", map[string]any{"signature_data": signature}}} {
		s := &protocolStub{session: &domain.ScanSession{ID: id, TenantID: tenant, StartedBy: uuid.New()}}
		r := testutil.NewJSONRequest(route.method, "/sessions/"+id.String()+"/"+route.path, route.body)
		r.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "protocol@test.invalid", "admin"))
		w := httptest.NewRecorder()
		protocolRouter(s).ServeHTTP(w, r)
		if w.Code != 403 || s.calls != 0 {
			t.Fatal("admin overwrote another actor session")
		}
	}
}
func TestProtocolHTTPStrictBodyListAndNoStore(t *testing.T) {
	tenant, actor, id, project, event := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	base := `{"session_type":"checkin","project_id":"` + project.String() + `","event_ids":["` + event.String() + `"]}`
	token := "Bearer " + testutil.MakeTestToken(actor, tenant, "protocol@test.invalid", "user")
	invalid := []string{base + `{}`, strings.Replace(base, `"checkin"`, `"inventory"`, 1), strings.Replace(base, event.String(), uuid.Nil.String(), 1), strings.Replace(base, `"event_ids":["`+event.String()+`"]`, `"event_ids":["`+event.String()+`","`+event.String()+`"]`, 1), strings.Replace(base, `"session_type":"checkin"`, `"session_type":"checkin","session_type":"checkout"`, 1), strings.Replace(base, `"session_type":"checkin"`, `"session_type":"checkin","signature_data":null`, 1), strings.Replace(base, `"session_type":"checkin"`, `"session_type":"checkin","unknown":1`, 1), strings.Replace(base, `"session_type":"checkin"`, `"session_type":"checkin","signature_data":"not png"`, 1), `null`, strings.Repeat(" ", 1<<20) + base}
	for _, raw := range invalid {
		s := &protocolStub{}
		r := httptest.NewRequest("PUT", "/sessions/"+id.String()+"/finalize", strings.NewReader(raw))
		r.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		protocolRouter(s).ServeHTTP(w, r)
		if w.Code != 400 || s.calls != 0 {
			t.Fatal("ambiguous finalization accepted", w.Code, raw[:min(len(raw), 100)])
		}
	}
	for _, query := range []string{"", "?project_id=" + uuid.Nil.String(), "?project_id=" + project.String() + "&page=0", "?project_id=" + project.String() + "&session_type=inventory", "?project_id=" + project.String() + "&page=1&page=2"} {
		s := &protocolStub{}
		r := httptest.NewRequest(http.MethodGet, "/sessions"+query, nil)
		r.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		protocolRouter(s).ServeHTTP(w, r)
		if w.Code != 400 || s.calls != 0 {
			t.Fatal("invalid list query accepted")
		}
	}
	s := &protocolStub{session: &domain.ScanSession{ID: id, StartedBy: actor}}
	r := httptest.NewRequest("GET", "/sessions?project_id="+project.String(), nil)
	r.Header.Set("Authorization", token)
	w := httptest.NewRecorder()
	protocolRouter(s).ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"total":0`) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("list metadata/cache incorrect")
	}
	r = httptest.NewRequest("GET", "/sessions/"+id.String()+"/protocol", nil)
	r.Header.Set("Authorization", token)
	w = httptest.NewRecorder()
	protocolRouter(s).ServeHTTP(w, r)
	var value struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"sha256", "signature_sha256", "manifest_json", "finalized_at"} {
		if string(value.Data[key]) != "null" {
			t.Fatal("legacy protocol invented proof", key)
		}
	}
}
