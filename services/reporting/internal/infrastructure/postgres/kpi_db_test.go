package postgres

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

// testPool legt ein eigenes Schema in der Wegwerf-Datenbank an.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, schema := context.Background(), "reporting_"+uuid.NewString()[:8]
	admin, err := pgxpool.New(ctx, dsn)
	must(t, err)
	_, err = admin.Exec(ctx, `CREATE SCHEMA `+schema)
	must(t, err)
	config, err := pgxpool.ParseConfig(dsn)
	must(t, err)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	must(t, err)
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	return pool
}

func migrated(t *testing.T) *pgxpool.Pool {
	pool := testPool(t)
	must(t, database.RunMigrations(context.Background(), pool, filepath.Join("..", "..", "..", "migrations")))
	return pool
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestKPISnapshotsInDatabase(t *testing.T) {
	pool, ctx := migrated(t), context.Background()
	repo, tenant, other := NewKPIRepo(pool), uuid.New(), uuid.New()
	snapshot := func(id uuid.UUID, date string, projects int) *domain.KPISnapshot {
		return &domain.KPISnapshot{ID: uuid.New(), TenantID: id, SnapshotDate: date, ActiveProjects: projects, MonthlyRevenue: 5_000_000_000,
			EquipmentStatus: map[string]int{"available": 2}, ProjectStatus: map[string]int{"active": projects}}
	}
	must(t, repo.Upsert(ctx, snapshot(tenant, "2026-03-30", 1)))
	must(t, repo.Upsert(ctx, snapshot(tenant, "2026-03-31", 2)))
	must(t, repo.Upsert(ctx, snapshot(tenant, "2026-03-31", 3))) // gleicher Tag: ersetzen
	must(t, repo.Upsert(ctx, snapshot(other, "2026-04-01", 9)))

	latest, err := repo.GetLatest(ctx, tenant)
	must(t, err)
	if latest.SnapshotDate != "2026-03-31" || latest.ActiveProjects != 3 || latest.MonthlyRevenue != 5_000_000_000 || latest.EquipmentStatus["available"] != 2 || latest.ProjectStatus["active"] != 3 {
		t.Fatalf("%+v", latest)
	}
	history, err := repo.GetHistory(ctx, tenant, "2026-01-01", "2026-12-31")
	must(t, err)
	if len(history) != 2 || history[0].SnapshotDate != "2026-03-30" {
		t.Fatalf("Verlauf: %+v", history)
	}
	if _, err := repo.GetLatest(ctx, uuid.New()); err == nil {
		t.Fatal("fremde Kennzahlen sichtbar")
	}
}
