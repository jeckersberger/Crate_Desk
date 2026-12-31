package httphandler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/rs/zerolog"
)

func TestCaseWrapperRejectsAmbiguousBodiesAndUnauthorizedRequests(t *testing.T) {
	var calls int
	var auth, path string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		auth = r.Header.Get("Authorization")
		path = r.URL.Path
		w.WriteHeader(503)
	}))
	defer upstream.Close()
	h := NewScanHandler(application.NewScanService(nil, nil, upstream.URL, zerolog.Nop()), zerolog.Nop())
	router := chi.NewRouter()
	router.Use(testutil.TestJWTMiddleware())
	router.Post("/case/{id}", h.CaseDispatch)
	router.Post("/resolve/{operation_id}", h.ResolveCaseDispatch)
	id, op, check, tenant, actor := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	valid := `{"operation_id":"` + op.String() + `","action":"checkout","expected_revision":3,"check_id":"` + check.String() + `","check_sha256":"proof","acknowledged_warning_ids":[],"expected_stock_revisions":[]}`
	token := "Bearer " + testutil.MakeTestToken(actor, tenant, "case@test.invalid", "user")
	tests := []struct {
		name, body, role, query string
		status                  int
	}{
		{"anonymous", valid, "", "", 401}, {"viewer", valid, "viewer", "", 403},
		{"unknown-field", strings.Replace(valid, `"action":"checkout"`, `"action":"checkout","unexpected":true`, 1), "user", "", 400},
		{"duplicate", strings.Replace(valid, `"action":"checkout"`, `"action":"checkout","action":"return"`, 1), "user", "", 400},
		{"trailing", valid + `{}`, "user", "", 400}, {"null", `null`, "user", "", 400},
		{"null-field", strings.Replace(valid, `"expected_revision":3`, `"expected_revision":null`, 1), "user", "", 400},
		{"oversize", strings.Repeat(" ", 1<<20) + valid, "user", "", 400},
		{"query", valid, "user", "?tenant_id=forged", 400},
		{"nonmovement", strings.Replace(valid, `"checkout"`, `"prepare"`, 1), "user", "", 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/case/"+id.String()+tt.query, strings.NewReader(tt.body))
			if tt.role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "case@test.invalid", tt.role))
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tt.status || calls != 0 {
				t.Fatalf("got %d upstream calls%d: %s", w.Code, calls, w.Body.String())
			}
		})
	}
	request := httptest.NewRequest("POST", "/case/"+id.String(), strings.NewReader(valid))
	request.Header.Set("Authorization", token)
	request.Header.Set("X-Tenant-ID", uuid.NewString())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, request)
	if w.Code != 503 || calls != 1 || auth != token || path != "/api/v1/flightcase-dispatches/"+id.String()+"/commands" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("wrapper did not forward authenticated unchanged group", w.Code, calls, path)
	}
	resolve := `{"target_id":"` + id.String() + `","action":"checkout","command":` + valid + `}`
	request = httptest.NewRequest("POST", "/resolve/"+op.String(), strings.NewReader(resolve))
	request.Header.Set("Authorization", token)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, request)
	if w.Code != 503 || calls != 2 || path != "/api/v1/flightcase-dispatches/operations/"+op.String()+"/resolve" {
		t.Fatal("resolver path failed", w.Code, path)
	}
	request = httptest.NewRequest("POST", "/case/"+id.String(), strings.NewReader(valid))
	request.Header.Set("Authorization", token)
	request.Header.Set("Idempotency-Key", uuid.NewString())
	w = httptest.NewRecorder()
	router.ServeHTTP(w, request)
	if w.Code != 400 || calls != 2 {
		t.Fatal("contradictory operation IDs forwarded")
	}
}
