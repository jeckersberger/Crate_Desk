package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/infrastructure/references"
)

// fullStack wires the real router, services, reference client and database.
// Only the inventory and project services are replaced by a small server.
type fullStack struct {
	t      *testing.T
	router http.Handler
	user   uuid.UUID
}

func newFullStack(t *testing.T, tenant, device, project uuid.UUID) *fullStack {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for insurance API tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := pgx.Identifier{"insurance_api_" + uuid.New().String()[:8]}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}

	names := map[string]string{"/api/v1/equipment/" + device.String(): "LED-Scheinwerfer", "/api/v1/projects/" + project.String(): "Stadtfest"}
	others := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, known := names[r.URL.Path]
		if !known || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": filepath.Base(r.URL.Path), "tenant_id": tenant, "name": name}})
	}))
	t.Cleanup(others.Close)

	logger := zerolog.Nop()
	checker := references.NewClient(others.URL, others.URL)
	policies, equipment, claims := postgres.NewPolicyRepo(pool), postgres.NewEquipmentRepo(pool), postgres.NewClaimRepo(pool)
	noop := func(next http.Handler) http.Handler { return next }
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	return &fullStack{t: t, user: uuid.New(), router: httphandler.NewRouter(
		httphandler.NewPolicyHandler(application.NewPolicyService(policies, logger), logger),
		httphandler.NewEquipmentHandler(application.NewEquipmentService(equipment, policies, checker, logger), logger),
		httphandler.NewClaimHandler(application.NewClaimService(claims, policies, checker, logger), logger),
		ok, ok, testutil.TestJWTMiddleware(), noop, noop, noop,
	)}
}

// call sends the body exactly as written and returns the data part of the answer.
func (s *fullStack) call(tenant uuid.UUID, role, method, path, body string, want int) any {
	s.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, testutil.WithAuth(req, s.user, tenant, "lager@example.invalid", role))
	if w.Code != want {
		s.t.Fatalf("%s %s: status %d, want %d: %s", method, path, w.Code, want, w.Body.String())
	}
	var envelope struct {
		Data any `json:"data"`
	}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			s.t.Fatal(err)
		}
	}
	return envelope.Data
}

func (s *fullStack) expect(data any, want map[string]any) {
	s.t.Helper()
	row, ok := data.(map[string]any)
	if !ok {
		s.t.Fatalf("expected an object, got %v", data)
	}
	for key, value := range want {
		if number, isInt := value.(int); isInt {
			value = float64(number)
		}
		if row[key] != value {
			s.t.Errorf("%s = %v, want %v", key, row[key], value)
		}
	}
}

// The bodies are the ones asserted in frontend/e2e/insurance.spec.ts.
func TestInterfaceRequestsAgainstDatabase(t *testing.T) {
	tenant, device, project := uuid.New(), uuid.New(), uuid.New()
	s := newFullStack(t, tenant, device, project)
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")

	policy := s.call(tenant, "manager", http.MethodPost, "/insurance-policies", `{"name":"Betriebshaftpflicht","provider":"Muster Versicherung","policy_number":"HV-2026","coverage_type":"liability","start_date":"2026-01-01","end_date":"2099-12-31","coverage_amount":5000000000,"deductible":50000,"premium":123429,"is_active":true,"notes":""}`, http.StatusCreated)
	policyPath := "/insurance-policies/" + policy.(map[string]any)["id"].(string)
	s.expect(s.call(tenant, "user", http.MethodGet, policyPath, "", http.StatusOK), map[string]any{"start_date": "2026-01-01", "end_date": "2099-12-31", "coverage_amount": 5000000000, "deductible": 50000, "premium": 123429, "is_active": true})

	assignment := `{"equipment_id":"` + device.String() + `","insured_value":189999}`
	added := s.call(tenant, "manager", http.MethodPost, policyPath+"/equipment", assignment, http.StatusCreated)
	s.expect(added, map[string]any{"equipment_name": "LED-Scheinwerfer", "insured_value": 189999})
	s.call(tenant, "manager", http.MethodPost, policyPath+"/equipment", assignment, http.StatusConflict)
	s.call(tenant, "manager", http.MethodDelete, policyPath+"/equipment/"+added.(map[string]any)["id"].(string), "", http.StatusNoContent)
	if rows, _ := s.call(tenant, "user", http.MethodGet, policyPath+"/equipment?page=1&per_page=100", "", http.StatusOK).([]any); len(rows) != 0 {
		t.Errorf("removed device is still assigned: %v", rows)
	}

	report := `{"policy_id":"` + policy.(map[string]any)["id"].(string) + `","equipment_id":"` + device.String() + `","project_id":"` + project.String() + `","claim_number":"","incident_date":"` + yesterday + `","damage_type":"water_damage","description":"Regen im Verstärker","damage_amount":250010,"claim_amount":0,"notes":""}`
	claimPath := func() string {
		claim := s.call(tenant, "manager", http.MethodPost, "/insurance-claims", report, http.StatusCreated)
		s.expect(claim, map[string]any{"status": "reported", "equipment_name": "LED-Scheinwerfer", "project_name": "Stadtfest", "incident_date": yesterday, "damage_amount": 250010})
		return "/insurance-claims/" + claim.(map[string]any)["id"].(string)
	}
	paid, refused := claimPath(), claimPath()

	s.expect(s.call(tenant, "manager", http.MethodPut, paid, `{"equipment_id":"`+device.String()+`","project_id":"","claim_number":"S-4711","incident_date":"`+yesterday+`","damage_type":"damage","description":"Display gebrochen","damage_amount":250000,"claim_amount":0}`, http.StatusOK), map[string]any{"claim_number": "S-4711", "project_name": "", "damage_amount": 250000})
	s.call(tenant, "manager", http.MethodPatch, paid+"/status", `{"status":"closed","amount":1}`, http.StatusConflict)
	for _, body := range []string{`{"status":"assessed","notes":"Totalschaden"}`, `{"status":"documented"}`, `{"status":"repair_approved"}`, `{"status":"claim_submitted","amount":200000}`, `{"status":"claim_approved","amount":180050}`, `{"status":"closed","amount":180050}`} {
		s.call(tenant, "manager", http.MethodPatch, paid+"/status", body, http.StatusOK)
	}
	s.call(tenant, "manager", http.MethodPut, paid, `{"insurer_notes":"Zahlung angekündigt","notes":""}`, http.StatusOK)
	s.expect(s.call(tenant, "user", http.MethodGet, paid, "", http.StatusOK), map[string]any{"status": "closed", "claim_amount": 200000, "approved_amount": 180050, "paid_amount": 180050, "insurer_notes": "Zahlung angekündigt"})
	history := s.call(tenant, "user", http.MethodGet, paid+"/history", "", http.StatusOK).([]any)
	if len(history) != 7 {
		t.Fatalf("history has %d entries, want 7", len(history))
	}

	s.call(tenant, "manager", http.MethodPatch, refused+"/status", `{"status":"rejected"}`, http.StatusBadRequest)
	s.expect(s.call(tenant, "manager", http.MethodPatch, refused+"/status", `{"status":"rejected","notes":"Grobe Fahrlässigkeit"}`, http.StatusOK), map[string]any{"status": "rejected", "rejection_reason": "Grobe Fahrlässigkeit"})
	s.expect(s.call(tenant, "manager", http.MethodPatch, refused+"/status", `{"status":"assessed"}`, http.StatusOK), map[string]any{"status": "assessed"})

	s.expect(s.call(tenant, "user", http.MethodGet, "/insurance-summary", "", http.StatusOK), map[string]any{"policies_active": 1, "annual_premium": 123429, "insured_equipment": 0, "claims_open": 1, "paid_this_year": 180050})

	stranger := uuid.New()
	for _, path := range []string{policyPath, paid, paid + "/history"} {
		s.call(stranger, "admin", http.MethodGet, path, "", http.StatusNotFound)
	}
	s.call(tenant, "user", http.MethodPatch, refused+"/status", `{"status":"documented"}`, http.StatusForbidden)
	s.call(tenant, "manager", http.MethodPost, policyPath+"/equipment", `{"equipment_id":"`+uuid.New().String()+`","insured_value":1}`, http.StatusNotFound)
}
