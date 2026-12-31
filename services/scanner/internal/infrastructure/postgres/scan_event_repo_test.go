package postgres

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

func TestPostgresScanHistoryPreservesAllocationSelector(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for scanner persistence test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "scanner_history_" + uuid.New().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
	})
	if err := database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	repo := NewScanEventRepo(pool)
	tenant, project, equipment, allocation := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	location := uuid.New()
	rating, lat, lng := 3, 48.1, 11.5
	session := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO scan_sessions(id,tenant_id,started_by) VALUES($1,$2,$3)`, session, tenant, uuid.New()); err != nil {
		t.Fatal(err)
	}
	event := &domain.ScanEvent{ID: uuid.New(), TenantID: tenant, UserID: uuid.New(), ProjectID: &project, EquipmentID: &equipment, AllocationID: &allocation,
		DeviceID: "scanner-one", Barcode: "CODE-1", RFIDTag: "TAG-1", ConditionRating: &rating, ConditionNotes: "Accepted damage", GPSLat: &lat, GPSLng: &lng, SessionID: &session,
		ToLocationID: &location, StockRevision: 7, SourceUnassigned: true, Action: domain.ActionCheckin, Quantity: 2, Disposition: "damaged", Timestamp: time.Date(2026, 9, 28, 12, 0, 0, 123456789, time.UTC), SyncedAt: time.Now()}
	if inserted, err := repo.CreateIfAbsent(ctx, event); err != nil || !inserted {
		t.Fatalf("insert: %v", err)
	}
	first := *event
	firstJSON, _ := json.Marshal(first)
	if event.Timestamp.Nanosecond()%1000 != 0 || event.CreatedAt.IsZero() {
		t.Fatal("first response is not the persisted timestamp representation")
	}
	// The service constructs a fresh event on replay; the repository must restore
	// every accepted field, including optional provenance and normalized times.
	replay := &domain.ScanEvent{ID: event.ID, TenantID: tenant, UserID: event.UserID, Action: event.Action, Timestamp: time.Now(), SyncedAt: time.Now()}
	if inserted, err := repo.CreateIfAbsent(ctx, replay); err != nil || inserted {
		t.Fatalf("duplicate: %v", err)
	}
	if !reflect.DeepEqual(first, *replay) {
		t.Fatalf("replay changed accepted event:\nfirst=%+v\nreplay=%+v", first, *replay)
	}
	replayJSON, _ := json.Marshal(replay)
	if string(firstJSON) != string(replayJSON) {
		t.Fatal("serialized replay receipt changed")
	}
	observation := &domain.ScanEvent{ID: uuid.New(), TenantID: tenant, UserID: event.UserID, EquipmentID: &equipment, Action: domain.ActionScan, Timestamp: time.Now(), SyncedAt: time.Now()}
	if err := repo.Create(ctx, observation); err != nil {
		t.Fatal(err)
	}
	items, count, err := repo.List(ctx, tenant, domain.ScanEventFilter{ProjectID: &project, Page: 1, PerPage: 20})
	if err != nil || count != 1 || len(items) != 1 {
		t.Fatalf("list: %d %v", count, err)
	}
	if !reflect.DeepEqual(first, *items[0]) {
		t.Fatal("history differs from accepted receipt")
	}
	foreign := *replay
	foreign.TenantID = uuid.New()
	if inserted, err := repo.CreateIfAbsent(ctx, &foreign); err == nil || inserted {
		t.Fatal("foreign event ID exposed or inserted")
	}
	if items[0].ToLocationID == nil || *items[0].ToLocationID != location || items[0].FromLocationID != nil || items[0].StockRevision != 7 || !items[0].SourceUnassigned {
		t.Fatal("location receipt lost in persistence")
	}
	if items[0].AllocationID == nil || *items[0].AllocationID != allocation || items[0].Quantity != 2 || items[0].Disposition != "damaged" {
		t.Fatal("accepted movement provenance lost")
	}
	_, count, err = repo.List(ctx, uuid.New(), domain.ScanEventFilter{Page: 1, PerPage: 20})
	if err != nil || count != 0 {
		t.Fatalf("tenant isolation: %d %v", count, err)
	}
}
