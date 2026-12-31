package httphandler_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/infrastructure/postgres"
)

func signature(t *testing.T) string {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewGray(image.Rect(0, 0, 500, 200))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buffer.Bytes())
}

// recentTour plans a tour that starts now and returns its path.
func (a api) recentTour(vehicle string) string {
	a.t.Helper()
	now := time.Now().UTC()
	created := a.must(201, "POST", "/transport-orders", tour(vehicle, now.Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339)))
	return "/transport-orders/" + created.(object)["id"].(string)
}

// inParallel runs the same request several times and counts the status codes.
func (a api) inParallel(method, path string, body interface{}) map[int]int {
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _, _ = a.call(method, path, body)
		}()
	}
	wg.Wait()
	count := map[int]int{}
	for _, code := range codes {
		count[code]++
	}
	return count
}

func TestIntegration_ImportItemsIsRepeatable(t *testing.T) {
	a := newAPI(t)
	path := a.recentTour(a.vehicle("Sprinter"))
	first, second := uuid.NewString(), uuid.NewString()
	load := object{"items": []object{
		{"equipment_id": first, "equipment_name": "Box", "quantity": 2, "weight_kg": 10.5, "volume_m3": 0.2},
		{"equipment_id": second, "equipment_name": "Kabel", "quantity": 5},
	}}
	if codes := a.inParallel("POST", path+"/items/import", load); codes[200] != 8 {
		t.Fatalf("simultaneous imports: %v", codes)
	}
	items := a.must(200, "GET", path+"/items", nil).([]interface{})
	if len(items) != 2 || items[0].(object)["weight_kg"] != 10.5 || items[1].(object)["weight_kg"] != nil {
		t.Fatalf("import must not create duplicates: %v", items)
	}
	again := a.must(200, "POST", path+"/items/import", load).(object)
	if len(again["added"].([]interface{})) != 0 || len(again["existing"].([]interface{})) != 2 {
		t.Fatalf("second import: %v", again)
	}

	// One wrong position rejects the whole import.
	a.must(400, "POST", path+"/items/import", object{"items": []object{{"equipment_id": uuid.NewString()}, {"equipment_id": uuid.NewString(), "quantity": -1}}})
	a.must(400, "POST", path+"/items/import", object{"items": []object{{"equipment_id": uuid.NewString(), "packlist_id": first}}})
	other, viewer := a, a
	other.tenantID, viewer.role = uuid.New(), "viewer"
	other.must(404, "POST", path+"/items/import", load)
	viewer.must(403, "POST", path+"/items/import", load)
	if n := len(a.must(200, "GET", path+"/items", nil).([]interface{})); n != 2 {
		t.Fatalf("rejected imports changed the load: %d", n)
	}
}

func TestIntegration_DeliveryProof(t *testing.T) {
	a := newAPI(t)
	path := a.recentTour(a.vehicle("Sprinter"))
	image, at := signature(t), time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	body := object{"recipient_name": "Kim Kunde", "delivered_at": at, "notes": "Rampe 3", "signature": image, "km_start": 100, "km_end": 140}
	a.must(409, "POST", path+"/delivery-proof", body)
	a.must(404, "GET", path+"/delivery-proof", nil)
	a.must(200, "PATCH", path+"/status", object{"status": "loading"})
	a.must(200, "PATCH", path+"/status", object{"status": "in_transit"})

	for name, change := range map[string]object{
		"no name": {"recipient_name": "  "}, "no time": {"delivered_at": nil}, "future": {"delivered_at": "2100-01-01T00:00:00Z"},
		"no image": {"signature": ""}, "data url": {"signature": "data:image/png;base64," + image}, "too large": {"signature": strings.Repeat("A", 700_000)},
		"wrong km": {"km_end": 99}, "unknown field": {"photo": "x"},
	} {
		invalid := object{}
		for key, value := range body {
			invalid[key] = value
		}
		for key, value := range change {
			invalid[key] = value
		}
		if code, _, message := a.call("POST", path+"/delivery-proof", invalid); code != 400 {
			t.Errorf("%s: %d %s", name, code, message)
		}
	}
	other := a
	other.tenantID = uuid.New()
	other.must(404, "POST", path+"/delivery-proof", body)
	for _, role := range []string{"viewer", "user"} {
		reader := a
		reader.role = role
		reader.must(403, "POST", path+"/delivery-proof", body)
	}
	if order := a.must(200, "GET", path, nil).(object); order["status"] != "in_transit" || order["has_delivery_proof"] != false || order["km_start"] != nil {
		t.Fatalf("rejected proofs must not change the tour: %v", order)
	}

	if codes := a.inParallel("POST", path+"/delivery-proof", body); codes[201] != 1 || codes[409] != 7 {
		t.Fatalf("exactly one proof expected: %v", codes)
	}
	order := a.must(200, "GET", path, nil).(object)
	if order["status"] != "delivered" || order["has_delivery_proof"] != true || order["km_end"] != 140.0 {
		t.Fatalf("delivered tour: %v", order)
	}
	viewer := a
	viewer.role = "viewer"
	proof := viewer.must(200, "GET", path+"/delivery-proof", nil).(object)
	if proof["recipient_name"] != "Kim Kunde" || proof["notes"] != "Rampe 3" || proof["signature_png"] != image || proof["recorded_by_email"] != "dispo@example.test" {
		t.Fatalf("stored proof: %v", proof)
	}
	if stored, err := time.Parse(time.RFC3339, proof["delivered_at"].(string)); err != nil || stored.UTC().Format(time.RFC3339) != at {
		t.Fatalf("delivered_at %v, want %s", proof["delivered_at"], at)
	}
	other.must(404, "GET", path+"/delivery-proof", nil)
	events := a.must(200, "GET", path+"/events", nil).([]interface{})
	if last := events[len(events)-1].(object); last["kind"] != "proof" || last["note"] != "Empfänger: Kim Kunde" {
		t.Fatalf("log: %v", last)
	}
	a.must(200, "PATCH", path+"/status", object{"status": "completed"})
	a.must(409, "POST", path+"/delivery-proof", body)
}

func migrate(t *testing.T, pool *pgxpool.Pool, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		content, err := os.ReadFile(filepath.Join(migrationsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(context.Background(), pool, dir); err != nil {
		t.Fatal(err)
	}
}

// The database itself protects stored proofs, and old rows survive the upgrade.
func TestIntegration_ProofMigrationAndImmutability(t *testing.T) {
	pool, ctx := testPool(t), context.Background()
	migrate(t, pool, "001_initial.sql", "002_capacity.sql", "003_packing_and_delivery.sql", "004_tours_and_fleet.sql")
	tenant, order := uuid.New(), uuid.New()
	exec := func(sql string, args ...interface{}) error { _, err := pool.Exec(ctx, sql, args...); return err }
	if err := exec(`INSERT INTO transport_orders (id, tenant_id, status) VALUES ($1, $2, 'delivered')`, order, tenant); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := exec(`INSERT INTO delivery_proofs (tenant_id, transport_order_id, signature_svg) VALUES ($1, $2, '<svg/>')`, tenant, order); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
			t.Fatal(err)
		}
	}
	if o, err := postgres.NewOrderRepo(pool).GetByID(ctx, order, tenant); err != nil || o.HasDeliveryProof {
		t.Fatalf("old rows without image are no proof: %+v %v", o, err)
	}
	insert := `INSERT INTO delivery_proofs (tenant_id, transport_order_id, recipient_name, delivered_by, signature_sha256, signature_png) VALUES ($1, $2, 'Kim', $1, repeat('a', 64), $3)`
	if err := exec(insert, tenant, order, make([]byte, 524289)); err == nil {
		t.Fatal("oversized image accepted")
	}
	if err := exec(insert, tenant, order, []byte{1}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`UPDATE delivery_proofs SET recipient_name = 'Andere Person'`, `DELETE FROM delivery_proofs`,
	} {
		if err := exec(statement); err == nil || !strings.Contains(err.Error(), "immutable") {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := exec(insert, tenant, order, []byte{1}); err == nil {
		t.Fatal("second proof accepted")
	}
}
