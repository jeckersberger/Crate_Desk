package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Each test owns a newly created schema. The supplied database is never reset.
func migrationTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL migration integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	schema := "migration_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		admin.Close()
		t.Fatalf("create isolated test schema: %v", err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("clean isolated test schema: %v", err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func execMigrationTest(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql); err != nil {
		t.Fatal(err)
	}
}

func migrationTestInt(t *testing.T, pool *pgxpool.Pool, sql string) int {
	t.Helper()
	var value int
	if err := pool.QueryRow(context.Background(), sql).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestMigrationsPreserveBusinessDataOnRestart(t *testing.T) {
	pool := migrationTestPool(t)
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", "CREATE TABLE stock (quantity int NOT NULL); INSERT INTO stock VALUES (10);")
	writeMigration(t, dir, "002_backfill.sql", "UPDATE stock SET quantity = quantity + 1;")
	writeMigration(t, dir, "001_init.down.sql", "DROP TABLE stock;")
	ctx := context.Background()
	if err := RunMigrations(ctx, pool, dir); err != nil {
		t.Fatal(err)
	}
	execMigrationTest(t, pool, "UPDATE stock SET quantity = 42")
	if err := RunMigrations(ctx, pool, dir); err != nil {
		t.Fatal(err)
	}
	if got := migrationTestInt(t, pool, "SELECT quantity FROM stock"); got != 42 {
		t.Fatalf("restart changed business data: quantity=%d", got)
	}
	writeMigration(t, dir, "003_upgrade.sql", "UPDATE stock SET quantity = quantity + 1;")
	for range 2 {
		if err := RunMigrations(ctx, pool, dir); err != nil {
			t.Fatal(err)
		}
	}
	if got := migrationTestInt(t, pool, "SELECT quantity FROM stock"); got != 43 {
		t.Fatalf("upgrade must run once, got quantity=%d", got)
	}
	if got := migrationTestInt(t, pool, "SELECT count(*) FROM "+migrationTable); got != 3 {
		t.Fatalf("expected 3 applied migrations, got %d", got)
	}
}

func TestMigrationsRollBackFailedBatch(t *testing.T) {
	pool := migrationTestPool(t)
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", "CREATE TABLE stock (quantity int);")
	writeMigration(t, dir, "002_invalid.sql", "INSERT INTO stock VALUES (1); SELECT * FROM nonexistent_table;")
	if err := RunMigrations(context.Background(), pool, dir); err == nil {
		t.Fatal("expected failed migration")
	}
	if got := migrationTestInt(t, pool, "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema()"); got != 0 {
		t.Fatalf("failed batch left %d tables behind", got)
	}
	writeMigration(t, dir, "002_invalid.sql", "INSERT INTO stock VALUES (1);")
	if err := RunMigrations(context.Background(), pool, dir); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationsRejectUntrackedDatabase(t *testing.T) {
	pool := migrationTestPool(t)
	execMigrationTest(t, pool, "CREATE TABLE stock (quantity int); INSERT INTO stock VALUES (42)")
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", "UPDATE stock SET quantity = 0;")
	err := RunMigrations(context.Background(), pool, dir)
	if err == nil || !strings.Contains(err.Error(), "reviewed baseline") {
		t.Fatalf("expected baseline rejection, got %v", err)
	}
	if got := migrationTestInt(t, pool, "SELECT quantity FROM stock"); got != 42 {
		t.Fatal("untracked business data changed")
	}
	if got := migrationTestInt(t, pool, "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename = '"+migrationTable+"'"); got != 0 {
		t.Fatal("untracked database was given a migration ledger")
	}
}

func TestMigrationsRejectEmptyLedgerWithExistingData(t *testing.T) {
	pool := migrationTestPool(t)
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", "CREATE TABLE stock (quantity int); INSERT INTO stock VALUES (42);")
	if err := RunMigrations(context.Background(), pool, dir); err != nil {
		t.Fatal(err)
	}
	execMigrationTest(t, pool, "DELETE FROM "+migrationTable)
	if err := RunMigrations(context.Background(), pool, dir); err == nil {
		t.Fatal("expected rejection of an empty ledger alongside existing data")
	}
	if got := migrationTestInt(t, pool, "SELECT quantity FROM stock"); got != 42 {
		t.Fatal("business data changed")
	}
}

func TestMigrationsPinSchemaInsteadOfMutatingSearchPathFallback(t *testing.T) {
	pool := migrationTestPool(t)
	fallback := "migration_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quotedFallback := pgx.Identifier{fallback}.Sanitize()
	execMigrationTest(t, pool, "CREATE SCHEMA "+quotedFallback)
	t.Cleanup(func() { execMigrationTest(t, pool, "DROP SCHEMA "+quotedFallback+" CASCADE") })
	execMigrationTest(t, pool, "CREATE TABLE "+quotedFallback+".stock (quantity int); INSERT INTO "+quotedFallback+".stock VALUES (42)")
	cfg := pool.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] += "," + fallback
	fallbackPool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fallbackPool.Close)
	dir := t.TempDir()
	// Without pinning, this UPDATE reaches the fallback schema and creates a
	// misleading migration ledger in the empty first schema.
	writeMigration(t, dir, "001_init.sql", "UPDATE stock SET quantity = 0;")
	if err := RunMigrations(context.Background(), fallbackPool, dir); err == nil {
		t.Fatal("expected isolated migration to reject a table in the fallback schema")
	}
	if got := migrationTestInt(t, pool, "SELECT quantity FROM "+quotedFallback+".stock"); got != 42 {
		t.Fatal("migration changed data outside its selected schema")
	}
}

func TestMigrationsRejectChangedOrMissingHistory(t *testing.T) {
	for _, change := range []string{"checksum", "missing", "inserted older version"} {
		t.Run(change, func(t *testing.T) {
			pool := migrationTestPool(t)
			dir := t.TempDir()
			writeMigration(t, dir, "001_init.sql", "CREATE TABLE stock (quantity int); INSERT INTO stock VALUES (42);")
			writeMigration(t, dir, "003_existing.sql", "SELECT 1;")
			if err := RunMigrations(context.Background(), pool, dir); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "checksum":
				writeMigration(t, dir, "001_init.sql", "UPDATE stock SET quantity = 0;")
			case "missing":
				if err := os.Remove(filepath.Join(dir, "001_init.sql")); err != nil {
					t.Fatal(err)
				}
			case "inserted older version":
				writeMigration(t, dir, "002_inserted.sql", "UPDATE stock SET quantity = 0;")
			}
			if err := RunMigrations(context.Background(), pool, dir); err == nil {
				t.Fatal("expected history mismatch")
			}
			if got := migrationTestInt(t, pool, "SELECT quantity FROM stock"); got != 42 {
				t.Fatal("business data changed after history mismatch")
			}
		})
	}
}

func TestMigrationsSerializeConcurrentStartup(t *testing.T) {
	pool := migrationTestPool(t)
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", "SELECT pg_sleep(0.1); CREATE TABLE stock (quantity int); INSERT INTO stock VALUES (1);")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- RunMigrations(ctx, pool, dir) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if got := migrationTestInt(t, pool, "SELECT sum(quantity) FROM stock"); got != 1 {
		t.Fatalf("concurrent migration ran more than once: %d", got)
	}
}

func TestMigrationsCancelWaitingForLock(t *testing.T) {
	pool := migrationTestPool(t)
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", "CREATE TABLE stock (quantity int);")
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(context.Background(), "SELECT pg_advisory_xact_lock(hashtext(current_database()), hashtext(current_schema()))"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := RunMigrations(ctx, pool, dir); err == nil {
		t.Fatal("expected migration lock wait to be cancelled")
	}
	if err := tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := RunMigrations(context.Background(), pool, dir); err != nil {
		t.Fatalf("cancelled startup prevented subsequent migration: %v", err)
	}
}

func TestRepositoryMigrationsApplyAndRestart(t *testing.T) {
	for _, dir := range repositoryMigrationDirs(t) {
		t.Run(filepath.Base(filepath.Dir(dir)), func(t *testing.T) {
			pool := migrationTestPool(t)
			for range 2 {
				if err := RunMigrations(context.Background(), pool, dir); err != nil {
					t.Fatal(err)
				}
			}
			migrations, err := readMigrations(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := migrationTestInt(t, pool, "SELECT count(*) FROM "+migrationTable); got != len(migrations) {
				t.Fatalf("expected %d migrations, got %d", len(migrations), got)
			}
		})
	}
}
