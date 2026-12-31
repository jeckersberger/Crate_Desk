package postgres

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
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
)

// bulkCore answers like the inventory service: known operation IDs first, then stock.
type bulkCore struct {
	booked  map[uuid.UUID]rental.Result
	refused map[uuid.UUID]bool // equipment without stock
	down    map[uuid.UUID]bool // equipment whose booking meets an outage
	calls   int
}

func (c *bulkCore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.calls++
	var command rental.Command
	_ = json.NewDecoder(r.Body).Decode(&command)
	result, known := c.booked[command.OperationID]
	switch {
	case known:
	case c.down[command.EquipmentID]:
		w.WriteHeader(http.StatusBadGateway)
		return
	case c.refused[command.EquipmentID]:
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"data":null,"error":{"code":"INSUFFICIENT_STOCK","message":"Zu wenig Bestand"}}`))
		return
	default:
		result = rental.Result{OperationID: command.OperationID, Action: command.Action, AcceptedAt: time.Now(), StockRevision: 1,
			Allocation: rental.Allocation{ID: uuid.New(), ProjectID: *command.ProjectID, EquipmentID: command.EquipmentID}}
		c.booked[command.OperationID] = result
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": result})
}

func bulkPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for scanner bulk test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := pgx.Identifier{"scanner_bulk_" + uuid.NewString()[:8]}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = strings.Trim(schema, `"`)
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for run := 0; run < 2; run++ { // empty and existing database
		if err := database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func TestPostgresBulkReportsEveryPositionAndNeverBooksTwice(t *testing.T) {
	ctx, pool := context.Background(), bulkPool(t)
	core := &bulkCore{booked: map[uuid.UUID]rental.Result{}, refused: map[uuid.UUID]bool{}, down: map[uuid.UUID]bool{}}
	server := httptest.NewServer(core)
	defer server.Close()
	repo := NewScanEventRepo(pool)
	service := application.NewScanService(repo, NewDeviceRepo(pool), server.URL, zerolog.Nop())
	tenant, foreign, user, project := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	var events []application.BulkScanEvent
	for range 5 {
		equipment := uuid.New()
		events = append(events, application.BulkScanEvent{EventID: uuid.NewString(), DeviceID: "gerät", Barcode: "B", EquipmentID: &equipment,
			ProjectID: &project, Action: domain.ActionCheckout, Quantity: 1, Timestamp: time.Now()})
	}
	send := func(tenant uuid.UUID, events ...application.BulkScanEvent) *application.BulkSyncResponse {
		t.Helper()
		result, err := service.BulkSync(ctx, tenant, user, application.BulkSyncRequest{Events: events}, "Bearer token")
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Results) != len(events) || result.Total != len(events) {
			t.Fatalf("incomplete answer %+v", result)
		}
		for i := range events {
			if result.Results[i].EventID != events[i].EventID {
				t.Fatal("results are not in the order sent")
			}
		}
		return result
	}
	expect := func(result *application.BulkSyncResponse, statuses ...string) {
		t.Helper()
		for i, status := range statuses {
			if result.Results[i].Status != status {
				t.Fatalf("position %d: %+v, want %s", i, result.Results[i], status)
			}
		}
	}
	stored := func(tenant uuid.UUID, want int64) {
		t.Helper()
		if _, total, err := repo.List(ctx, tenant, domain.ScanEventFilter{Page: 1, PerPage: 50}); err != nil || total != want {
			t.Fatalf("history holds %d of %d: %v", total, want, err)
		}
	}

	// A refusal in the middle no longer hides the others; an outage leaves the rest untouched.
	core.refused[*events[1].EquipmentID], core.down[*events[3].EquipmentID] = true, true
	result := send(tenant, events...)
	expect(result, application.BulkBooked, application.BulkRejected, application.BulkBooked, application.BulkUnclear, application.BulkNotProcessed)
	if result.Inserted != 2 || result.Rejected != 1 || result.Skipped != 0 || result.Results[1].Code != "INSUFFICIENT_STOCK" || result.Results[1].Message != "Zu wenig Bestand" {
		t.Fatalf("%+v", result)
	}
	if core.calls != 4 {
		t.Fatalf("%d calls, the last position must not be tried", core.calls)
	}
	if len(result.Events) != 2 {
		t.Fatalf("%d receipts", len(result.Events))
	}
	stored(tenant, 2)

	// The same request completes the rest without booking anything again.
	core.down, core.refused = nil, nil
	expect(send(tenant, events...), application.BulkAlreadyBooked, application.BulkBooked, application.BulkAlreadyBooked, application.BulkBooked, application.BulkBooked)
	if len(core.booked) != 5 {
		t.Fatalf("%d movements booked", len(core.booked))
	}
	stored(tenant, 5)

	// Observations share the request and are reported the same way.
	scan := application.BulkScanEvent{EventID: uuid.NewString(), DeviceID: "gerät", Barcode: "C", Action: domain.ActionScan, Timestamp: time.Now()}
	expect(send(tenant, scan, events[0]), application.BulkBooked, application.BulkAlreadyBooked)
	expect(send(tenant, scan, events[0]), application.BulkAlreadyBooked, application.BulkAlreadyBooked)
	stored(tenant, 6)

	// Another tenant with the same IDs neither sees nor reuses these bookings.
	stored(foreign, 0)
	expect(send(foreign, events[0], events[1]), application.BulkBooked, application.BulkBooked)
	stored(foreign, 2)
	stored(tenant, 6)

	// What the history cannot hold is refused before any position is booked.
	calls := core.calls
	broken, equipment := events[0], uuid.New()
	broken.EventID, broken.EquipmentID, broken.Barcode = uuid.NewString(), &equipment, strings.Repeat("x", 256)
	fresh := events[1]
	fresh.EventID = uuid.NewString()
	badQuantity, badCondition := scan, scan
	badQuantity.EventID, badQuantity.Quantity = uuid.NewString(), -1
	badCondition.EventID, badCondition.Disposition = uuid.NewString(), "kaputt"
	for name, request := range map[string][]application.BulkScanEvent{
		"too long": {fresh, broken}, "same id twice": {fresh, fresh}, "negative quantity": {fresh, badQuantity}, "unknown condition": {fresh, badCondition},
	} {
		if _, err := service.BulkSync(ctx, tenant, user, application.BulkSyncRequest{Events: request}, "Bearer token"); err == nil || core.calls != calls {
			t.Fatalf("%s: %v, %d calls", name, err, core.calls-calls)
		}
	}
	stored(tenant, 6)
}
