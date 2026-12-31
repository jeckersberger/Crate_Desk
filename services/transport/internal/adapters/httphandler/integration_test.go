package httphandler_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/application"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/infrastructure/crewclient"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/infrastructure/routing"
)

const migrationsDir = "../../../migrations"

// testPool creates an isolated schema in the disposable test database.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL transport tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"transport_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = strings.Trim(schema, `"`)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return pool
}

type api struct {
	t        *testing.T
	router   http.Handler
	tenantID uuid.UUID
	role     string
	// userID is the signed-in account; without it every call uses another one.
	userID uuid.UUID
	crew   *fakeCrew
	// routes answers like openrouteservice.
	routes *fakeRoutes
}

func newAPI(t *testing.T) api {
	pool := testPool(t)
	if err := database.RunMigrations(context.Background(), pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	vehicles, orders, tx := postgres.NewVehicleRepo(pool), postgres.NewOrderRepo(pool), postgres.NewTxManager(pool)
	crew, routes := newFakeCrew(t), newFakeRoutes(t)
	vault, err := maildelivery.NewCodec(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	noop := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	router := httphandler.NewRouter(
		httphandler.NewVehicleHandler(application.NewVehicleService(vehicles, orders, tx, zerolog.Nop())),
		httphandler.NewOrderHandler(application.NewOrderService(application.OrderRepositories{
			Orders: orders, Items: postgres.NewItemRepo(pool), Costs: postgres.NewCostRepo(pool),
			Events: postgres.NewEventRepo(pool), Proofs: postgres.NewProofRepo(pool), Vehicles: vehicles, Drivers: crewclient.New(crew.URL), Tx: tx,
		}, zerolog.Nop())),
		httphandler.NewRouteHandler(application.NewRouteService(postgres.NewRouteAccessRepo(pool), routing.New(routes.URL), vault, zerolog.Nop())).WithCredential(serviceKey),
		health, health, testutil.TestJWTMiddleware(), noop, noop, noop)
	return api{t: t, router: router, tenantID: uuid.New(), role: "admin", crew: crew, routes: routes}
}

type object = map[string]interface{}

func (a api) call(method, path string, body interface{}) (int, interface{}, string) {
	userID := a.userID
	if userID == uuid.Nil {
		userID = uuid.New()
	}
	req := testutil.WithAuth(testutil.NewJSONRequest(method, "/api/v1"+path, body), userID, a.tenantID, "dispo@example.test", a.role)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	var envelope struct {
		Data  interface{}
		Error *struct{ Message string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		a.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
	}
	message := ""
	if envelope.Error != nil {
		message = envelope.Error.Message
	}
	return w.Code, envelope.Data, message
}

func (a api) must(status int, method, path string, body interface{}) interface{} {
	a.t.Helper()
	code, data, message := a.call(method, path, body)
	if code != status {
		a.t.Fatalf("%s %s: status %d (%s), want %d", method, path, code, message, status)
	}
	return data
}

func tour(vehicle interface{}, from, to string) object {
	return object{"vehicle_id": vehicle, "scheduled_at": from, "arrival_at": to}
}

func (a api) vehicle(name string) string {
	a.t.Helper()
	return a.must(201, "POST", "/vehicles", object{"name": name, "type": "van", "payload_kg": 1000, "volume_m3": 10.8}).(object)["id"].(string)
}

func TestIntegration_VehicleLifecycle(t *testing.T) {
	a := newAPI(t)
	created := a.must(201, "POST", "/vehicles", object{
		"name": "Sprinter", "license_plate": "M-CD 100", "type": "van", "payload_kg": 1200, "volume_m3": 10.8,
		"loading_length_cm": 420, "license_class": "B", "odometer_km": 50000, "hu_due_date": "2027-03-31", "notes": "Ladebordwand",
	}).(object)
	path := "/vehicles/" + created["id"].(string)
	loaded := a.must(200, "GET", path, nil).(object)
	for key, want := range (object{
		"volume_m3": 10.8, "loading_length_cm": 420.0, "license_class": "B", "current_odometer_km": 50000.0,
		"hu_due_date": "2027-03-31", "uvv_due_date": nil, "status": "available",
	}) {
		if loaded[key] != want {
			t.Errorf("%s = %v, want %v", key, loaded[key], want)
		}
	}
	updated := a.must(200, "PUT", path, object{"name": "Sprinter 2", "type": "truck", "payload_kg": 900, "volume_m3": 11}).(object)
	if updated["name"] != "Sprinter 2" || updated["hu_due_date"] != nil || updated["loading_length_cm"] != nil || updated["payload_kg"] != 900.0 {
		t.Fatalf("update must replace the data: %v", updated)
	}
	a.must(400, "PUT", path, object{"name": "X", "is_active": false})
	for _, status := range []string{"maintenance", "retired", "available"} {
		if got := a.must(200, "PATCH", path+"/status", object{"status": status}).(object)["status"]; got != status {
			t.Fatalf("status %v, want %s", got, status)
		}
	}
	a.must(200, "DELETE", path, nil)
	a.must(404, "GET", path, nil)
}

func TestIntegration_TourWorkflow(t *testing.T) {
	a := newAPI(t)
	vehicle, project := a.vehicle("Sprinter"), uuid.NewString()
	plan := tour(vehicle, "2026-05-01T08:00:00+02:00", "2026-05-01T12:00:00+02:00")
	plan["project_id"], plan["driver_id"], plan["notes"] = project, a.crew.member(a.tenantID, nil), "Halle 3"
	created := a.must(201, "POST", "/transport-orders", plan).(object)
	path := "/transport-orders/" + created["id"].(string)

	item := a.must(201, "POST", path+"/items", object{
		"equipment_id": uuid.NewString(), "equipment_name": "Line Array", "quantity": 4, "weight_kg": 260.5, "volume_m3": 0.35,
	}).(object)
	a.must(201, "POST", path+"/items", object{"equipment_id": uuid.NewString(), "equipment_name": "Kabelkiste"})
	capacity := a.must(200, "POST", path+"/capacity-check", nil).(object)
	if capacity["used_kg"] != 1042.0 || capacity["used_m3"] != 1.4 || capacity["fits_weight"] != false || capacity["items_without_weight"] != 1.0 {
		t.Fatalf("weights must be stored and summed: %v", capacity)
	}

	a.must(200, "PATCH", path+"/status", object{"status": "loading"})
	if code, _, message := a.call("PATCH", path+"/status", object{"status": "in_transit"}); code != 409 || !strings.Contains(message, "Nutzlast") {
		t.Fatalf("overweight departure: %d %s", code, message)
	}
	a.must(200, "PUT", path+"/items/"+item["id"].(string), object{"quantity": 2, "weight_kg": 260.5, "volume_m3": 0.35})
	a.must(200, "PATCH", path+"/status", object{"status": "in_transit", "km_start": 50000})
	if status := a.must(200, "GET", "/vehicles/"+vehicle, nil).(object)["status"]; status != "in_use" {
		t.Fatalf("vehicle status %v", status)
	}
	a.must(409, "PATCH", "/vehicles/"+vehicle+"/status", object{"status": "maintenance"})
	a.must(409, "DELETE", path+"/items/"+item["id"].(string), nil)
	a.must(409, "PUT", path, plan)
	a.must(200, "PATCH", path+"/status", object{"status": "delivered"})
	a.must(400, "PATCH", path+"/status", object{"status": "completed", "km_end": 49999})
	done := a.must(200, "PATCH", path+"/status", object{"status": "completed", "km_end": 50120}).(object)
	if done["status"] != "completed" || done["completed_at"] == nil || done["loaded_weight_kg"] != 521.0 || done["item_count"] != 2.0 {
		t.Fatalf("completed tour: %v", done)
	}
	a.must(200, "PATCH", path+"/mileage", object{"km_end": 50110})

	cost := a.must(201, "POST", path+"/costs", object{"cost_type": "fuel", "amount_cents": 8550}).(object)
	a.must(201, "POST", path+"/costs", object{"cost_type": "toll", "amount_cents": 1200, "notes": "A9"})
	a.must(200, "DELETE", path+"/costs/"+cost["id"].(string), nil)
	a.must(201, "POST", path+"/events", object{"note": "Schlüssel im Büro"})

	order := a.must(200, "GET", path, nil).(object)
	if order["total_cost_cents"] != 1200.0 || order["km_end"] != 50110.0 {
		t.Fatalf("reloaded tour: %v", order)
	}
	kinds := ""
	for _, event := range a.must(200, "GET", path+"/events", nil).([]interface{}) {
		kinds += event.(object)["kind"].(string) + " "
	}
	if kinds != "created status status status status mileage note " {
		t.Fatalf("log: %s", kinds)
	}
	if v := a.must(200, "GET", "/vehicles/"+vehicle, nil).(object); v["status"] != "available" || v["current_odometer_km"] != 50110.0 {
		t.Fatalf("vehicle after tour: %v", v)
	}
	summary := a.must(200, "GET", "/transport-orders/summary?from=2020-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", nil).(object)
	if summary["km_driven"] != 110.0 || summary["completed_orders"] != 1.0 || summary["open_orders"] != 0.0 || summary["cost_cents"] != 1200.0 {
		t.Fatalf("summary: %v", summary)
	}
	if n := len(a.must(200, "GET", "/transport-orders?project_id="+project+"&status=completed", nil).([]interface{})); n != 1 {
		t.Fatalf("project tours: %d", n)
	}
	if n := len(a.must(200, "GET", "/transport-orders?status=open", nil).([]interface{})); n != 0 {
		t.Fatalf("open tours: %d", n)
	}
	a.must(400, "GET", "/transport-orders?status=garbage", nil)
	a.must(409, "DELETE", "/vehicles/"+vehicle, nil)
	a.must(200, "PATCH", "/vehicles/"+vehicle+"/status", object{"status": "retired"})
	a.must(409, "POST", "/transport-orders", tour(vehicle, "2026-06-01T08:00:00Z", "2026-06-01T12:00:00Z"))
}

func TestIntegration_NoDoubleBooking(t *testing.T) {
	a := newAPI(t)
	vehicle, other := a.vehicle("A"), a.vehicle("B")
	first := a.must(201, "POST", "/transport-orders", tour(vehicle, "2026-05-01T08:00:00Z", "2026-05-01T12:00:00Z")).(object)["id"].(string)
	a.must(409, "POST", "/transport-orders", tour(vehicle, "2026-05-01T11:59:00Z", "2026-05-01T14:00:00Z"))
	a.must(409, "POST", "/transport-orders", tour(vehicle, "2026-05-01T07:00:00Z", "2026-05-01T14:00:00Z"))
	a.must(201, "POST", "/transport-orders", tour(vehicle, "2026-05-01T12:00:00Z", "2026-05-01T14:00:00Z"))
	moved := a.must(201, "POST", "/transport-orders", tour(other, "2026-05-01T08:00:00Z", "2026-05-01T12:00:00Z")).(object)["id"].(string)
	a.must(409, "PUT", "/transport-orders/"+moved, tour(vehicle, "2026-05-01T08:00:00Z", "2026-05-01T12:00:00Z"))
	a.must(200, "PUT", "/transport-orders/"+first, tour(vehicle, "2026-05-01T08:30:00Z", "2026-05-01T12:00:00Z"))
	a.must(409, "PATCH", "/vehicles/"+vehicle+"/status", object{"status": "retired"})
	a.must(200, "PATCH", "/transport-orders/"+first+"/status", object{"status": "cancelled"})
	a.must(200, "PUT", "/transport-orders/"+moved, tour(vehicle, "2026-05-01T08:00:00Z", "2026-05-01T12:00:00Z"))

	// Simultaneous requests must not slip past the check.
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _, _ = a.call("POST", "/transport-orders", tour(vehicle, "2026-07-01T08:00:00Z", "2026-07-01T12:00:00Z"))
		}()
	}
	wg.Wait()
	created := 0
	for _, code := range codes {
		if code == 201 {
			created++
		} else if code != 409 {
			t.Errorf("unexpected status %d", code)
		}
	}
	if created != 1 {
		t.Fatalf("%d concurrent bookings accepted", created)
	}
}

func TestIntegration_TenantAndRoleSeparation(t *testing.T) {
	a := newAPI(t)
	vehicle := a.vehicle("A")
	order := "/transport-orders/" + a.must(201, "POST", "/transport-orders", tour(vehicle, "2026-05-01T08:00:00Z", "2026-05-01T12:00:00Z")).(object)["id"].(string)
	item := order + "/items/" + a.must(201, "POST", order+"/items", object{"equipment_id": uuid.NewString()}).(object)["id"].(string)
	cost := order + "/costs/" + a.must(201, "POST", order+"/costs", object{"cost_type": "fuel", "amount_cents": 1}).(object)["id"].(string)

	b := a
	b.tenantID = uuid.New()
	for _, path := range []string{"/vehicles", "/transport-orders"} {
		if n := len(b.must(200, "GET", path, nil).([]interface{})); n != 0 {
			t.Fatalf("%s leaks %d rows", path, n)
		}
	}
	plan := tour(nil, "2026-05-01T08:00:00Z", "2026-05-01T12:00:00Z")
	for _, c := range []struct {
		method, path string
		body         interface{}
	}{
		{"GET", "/vehicles/" + vehicle, nil}, {"PUT", "/vehicles/" + vehicle, object{"name": "X"}},
		{"PATCH", "/vehicles/" + vehicle + "/status", object{"status": "retired"}}, {"DELETE", "/vehicles/" + vehicle, nil},
		{"GET", order, nil}, {"PUT", order, plan}, {"PATCH", order + "/status", object{"status": "loading"}},
		{"GET", order + "/items", nil}, {"GET", order + "/costs", nil}, {"GET", order + "/events", nil},
		{"POST", order + "/items", object{"equipment_id": uuid.NewString()}}, {"DELETE", item, nil}, {"DELETE", cost, nil},
		{"POST", order + "/costs", object{"cost_type": "fuel", "amount_cents": 1}}, {"POST", order + "/events", object{"note": "x"}},
		{"POST", "/transport-orders", tour(vehicle, "2026-08-01T08:00:00Z", "2026-08-01T12:00:00Z")},
	} {
		b.must(404, c.method, c.path, c.body)
	}

	viewer := a
	viewer.role = "viewer"
	viewer.must(200, "GET", order, nil)
	viewer.must(200, "POST", order+"/capacity-check", nil)
	viewer.must(403, "PATCH", order+"/status", object{"status": "loading"})
	viewer.must(403, "PATCH", "/vehicles/"+vehicle+"/status", object{"status": "retired"})
	viewer.must(403, "POST", order+"/items", object{"equipment_id": uuid.NewString()})
	manager := a
	manager.role = "manager"
	manager.must(403, "DELETE", "/vehicles/"+vehicle, nil)
}

// The upgrade must keep data written by the released schema (migrations 1-3).
func TestIntegration_MigrationUpgradesExistingData(t *testing.T) {
	pool, ctx := testPool(t), context.Background()
	old := t.TempDir()
	for _, name := range []string{"001_initial.sql", "002_capacity.sql", "003_packing_and_delivery.sql"} {
		content, err := os.ReadFile(filepath.Join(migrationsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(old, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(ctx, pool, old); err != nil {
		t.Fatal(err)
	}
	tenant, vehicle, order := uuid.New(), uuid.New(), uuid.New()
	for _, statement := range []struct {
		sql  string
		args []interface{}
	}{
		{`INSERT INTO vehicles (id, tenant_id, name, type, capacity_kg, volume_m3, is_active) VALUES ($1, $2, 'Alt', 'lkw', 7500, 30, NULL)`, []interface{}{vehicle, tenant}},
		{`INSERT INTO transport_orders (id, tenant_id, vehicle_id, status, scheduled_at) VALUES ($1, $2, $3, NULL, '2026-05-01T08:00:00Z')`, []interface{}{order, tenant, vehicle}},
		{`INSERT INTO transport_items (order_id, equipment_id, quantity) VALUES ($1, gen_random_uuid(), 3)`, []interface{}{order}},
	} {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
			t.Fatal(err)
		}
	}
	v, err := postgres.NewVehicleRepo(pool).GetByID(ctx, vehicle, tenant)
	if err != nil || v.Type != "truck" || v.PayloadKg != 7500 || v.VolumeM3 != 30 || !v.IsActive {
		t.Fatalf("vehicle after upgrade: %+v %v", v, err)
	}
	o, err := postgres.NewOrderRepo(pool).GetByID(ctx, order, tenant)
	if err != nil || o.Status != "planned" || o.ArrivalAt != nil || o.ItemCount != 1 {
		t.Fatalf("order after upgrade: %+v %v", o, err)
	}
	items, err := postgres.NewItemRepo(pool).ListByOrder(ctx, order, tenant)
	if err != nil || len(items) != 1 || items[0].Quantity != 3 || items[0].WeightKg != nil {
		t.Fatalf("items after upgrade: %+v %v", items, err)
	}
}
