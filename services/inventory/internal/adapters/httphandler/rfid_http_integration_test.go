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

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"github.com/rs/zerolog"
)

func realRFIDHTTP(t *testing.T) (http.Handler, *pgxpool.Pool, uuid.UUID, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "rfid_http_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	tenant, item := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'HTTP RFID','available','operational',1,1,true)`, item, tenant); err != nil {
		t.Fatal(err)
	}
	logger := zerolog.Nop()
	service := application.NewEquipmentService(postgres.NewEquipmentRepo(pool), postgres.NewHistoryRepo(pool), logger)
	passthrough := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }
	router := httphandler.NewRouter(
		httphandler.NewEquipmentHandler(service, logger), nil, nil, nil, nil, nil, nil,
		httphandler.NewScanResolveHandler(service, logger), health, health,
		testutil.TestJWTMiddleware(), passthrough, passthrough, passthrough,
		httphandler.NewRentalHandler(postgres.NewRentalRepo(pool), "", ""),
	)
	return router, pool, tenant, item
}

func rfidHTTPCall(router http.Handler, method, path string, body any, actor, tenant uuid.UUID, role string) *httptest.ResponseRecorder {
	req := testutil.NewJSONRequest(method, path, body)
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "rfid@example.invalid", role))
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRFIDHTTPRealPGCommandsRolesAndLegacyBypass(t *testing.T) {
	router, pool, tenant, item := realRFIDHTTP(t)
	admin := uuid.New()
	path := "/api/v1/equipment/" + item.String()
	initial := rfidHTTPCall(router, "GET", path+"/rfid", nil, admin, tenant, "user")
	if initial.Code != 200 || !strings.Contains(initial.Body.String(), `"rfid_tag":null`) {
		t.Fatalf("initial %d %s", initial.Code, initial.Body.String())
	}
	command := map[string]any{"operation_id": uuid.New(), "action": "bind", "expected_revision": 0, "reason": " inspected ", "rfid_tag": " a1b2 "}
	for _, tc := range []struct {
		role string
		want int
	}{{"", 401}, {"user", 403}, {"finance", 403}, {"manager", 200}} {
		body := command
		if tc.want == 200 {
			body = map[string]any{"operation_id": uuid.New(), "action": "bind", "expected_revision": 0, "reason": " inspected ", "rfid_tag": " a1b2 "}
		}
		w := rfidHTTPCall(router, "POST", path+"/rfid-commands", body, admin, tenant, tc.role)
		if w.Code != tc.want {
			t.Fatalf("role %s: %d %s", tc.role, w.Code, w.Body.String())
		}
		if tc.want == 200 {
			var response struct {
				Data rfid.Result `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Data.ActorID != admin || response.Data.After.RFIDRevision != 1 || response.Data.After.RFIDTag == nil || *response.Data.After.RFIDTag != "A1B2" {
				t.Fatalf("receipt %+v", response.Data)
			}
		}
	}
	for _, tc := range []struct {
		method, route string
		body          any
	}{
		{"PATCH", path + "/rfid", map[string]any{"rfid_tag": "FFFF"}},
		{"POST", "/api/v1/equipment/", map[string]any{"name": "Bypass", "quantity_total": 1, "rfid_tag": "FFFF"}},
	} {
		w := rfidHTTPCall(router, tc.method, tc.route, tc.body, admin, tenant, "admin")
		if w.Code != 409 {
			t.Fatalf("legacy bypass %d %s", w.Code, w.Body.String())
		}
	}
	w := rfidHTTPCall(router, "POST", path+"/rfid-commands", map[string]any{"operation_id": uuid.New(), "action": "unbind", "expected_revision": 1, "reason": "removed after check"}, admin, tenant, "admin")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"rfid_tag":null`) {
		t.Fatalf("admin unbind %d %s", w.Code, w.Body.String())
	}
	w = rfidHTTPCall(router, "GET", path+"/rfid", nil, admin, uuid.New(), "admin")
	if w.Code != 404 {
		t.Fatalf("foreign snapshot %d", w.Code)
	}
	w = rfidHTTPCall(router, "POST", path+"/rfid-commands", map[string]any{"operation_id": uuid.New(), "action": "unbind", "expected_revision": 1, "reason": "remove"}, admin, uuid.New(), "admin")
	if w.Code != 404 {
		t.Fatalf("foreign command %d %s", w.Code, w.Body.String())
	}
	var tag *string
	if err := pool.QueryRow(context.Background(), `SELECT rfid_tag FROM equipment WHERE id=$1`, item).Scan(&tag); err != nil || tag != nil {
		t.Fatalf("unexpected tag after unbind %v %v", tag, err)
	}
}

func TestRFIDHTTPRealPGTypedAndAmbiguousResolution(t *testing.T) {
	router, pool, tenant, item := realRFIDHTTP(t)
	actor, other, third := uuid.New(), uuid.New(), uuid.New()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE equipment SET barcode='AABB',serial_number='SER-1' WHERE id=$1`, item); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,rfid_tag,serial_number,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'Tag target',' aabb ','SER-2','available','operational',1,1,true),($3,$2,'Serial duplicate',NULL,'SER-1','available','operational',1,1,true)`, other, tenant, third); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path   string
		want   int
		target uuid.UUID
	}{
		{"/api/v1/scan/resolve/AABB", 409, uuid.Nil},
		{"/api/v1/scan/resolve/AABB?kind=rfid", 200, other},
		{"/api/v1/scan/resolve/AABB?kind=barcode", 200, item},
		{"/api/v1/scan/resolve/SER-1?kind=serial", 409, uuid.Nil},
		{"/api/v1/scan/resolve/AABB?kind=serial", 404, uuid.Nil},
		{"/api/v1/scan/resolve/AABB?kind=wrong", 400, uuid.Nil},
		{"/api/v1/scan/resolve/AABB?kind=", 400, uuid.Nil},
		{"/api/v1/scan/resolve/AABB?kind=rfid&kind=barcode", 400, uuid.Nil},
	} {
		w := rfidHTTPCall(router, "GET", tc.path, nil, actor, tenant, "user")
		if w.Code != tc.want || (tc.target != uuid.Nil && !strings.Contains(w.Body.String(), tc.target.String())) {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
	pool.Close()
	w := rfidHTTPCall(router, "GET", "/api/v1/scan/resolve/AABB?kind=rfid", nil, actor, tenant, "user")
	if w.Code != 500 {
		t.Fatalf("database failure mapped to %d: %s", w.Code, w.Body.String())
	}
}
