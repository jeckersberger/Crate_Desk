package database

import (
	"context"
	"strings"
	"testing"
)

const adoptInit = "CREATE TABLE stock (id serial PRIMARY KEY, quantity int NOT NULL DEFAULT 0, note text);"

func adoptMigrations(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", adoptInit)
	writeMigration(t, dir, "002_price.sql", "ALTER TABLE stock ADD COLUMN price bigint DEFAULT 0; CREATE INDEX idx_stock_price ON stock (price);")
	writeMigration(t, dir, "003_cents.sql", "ALTER TABLE stock ADD COLUMN currency text; UPDATE stock SET price = price * 100;")
	return dir
}

func helperDatabases() string {
	return "SELECT count(*) FROM pg_database WHERE datname LIKE 'cratedesk_baseline_%'"
}

func TestAdoptsUntrackedReleaseAndRunsOnlyNewerMigrations(t *testing.T) {
	pool := migrationTestPool(t)
	before := migrationTestInt(t, pool, helperDatabases())
	execMigrationTest(t, pool, adoptInit+"ALTER TABLE stock ADD COLUMN price bigint DEFAULT 0; CREATE INDEX idx_stock_price ON stock (price); INSERT INTO stock (quantity, price) VALUES (42, 7)")
	dir := adoptMigrations(t)
	for range 2 {
		if err := RunMigrations(context.Background(), pool, dir); err != nil {
			t.Fatal(err)
		}
	}
	if got := migrationTestInt(t, pool, "SELECT quantity * 10000 + price FROM stock"); got != 420700 {
		t.Fatalf("expected untouched quantity and one price conversion, got %d", got)
	}
	if got := migrationTestInt(t, pool, "SELECT count(*) FROM "+migrationTable); got != 3 {
		t.Fatalf("expected complete history, got %d entries", got)
	}
	if got := migrationTestInt(t, pool, helperDatabases()); got > before {
		t.Fatal("helper database was left behind")
	}
}

func TestAdoptionRelaxesStricterColumn(t *testing.T) {
	pool := migrationTestPool(t)
	execMigrationTest(t, pool, adoptInit+"ALTER TABLE stock ADD COLUMN price bigint NOT NULL DEFAULT 0; CREATE INDEX idx_stock_price ON stock (price); INSERT INTO stock (quantity) VALUES (42)")
	if err := RunMigrations(context.Background(), pool, adoptMigrations(t)); err != nil {
		t.Fatal(err)
	}
	if got := migrationTestInt(t, pool, "SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'stock' AND column_name = 'price' AND is_nullable = 'YES'"); got != 1 {
		t.Fatal("column was not aligned with the release")
	}
}

func TestAdoptionRejectsDeviatingOrAmbiguousStructure(t *testing.T) {
	for name, tc := range map[string]struct{ sql, extra, want string }{
		"extra column":     {adoptInit + "ALTER TABLE stock ADD COLUMN custom text;", "", "unexpected column stock.custom text"},
		"missing not null": {adoptInit + "ALTER TABLE stock ALTER COLUMN quantity DROP NOT NULL;", "", "nullable column stock.quantity"},
		"ambiguous step":   {adoptInit, "UPDATE stock SET quantity = quantity + 1;", "matches several releases"},
	} {
		t.Run(name, func(t *testing.T) {
			pool := migrationTestPool(t)
			execMigrationTest(t, pool, tc.sql+"INSERT INTO stock (quantity) VALUES (42)")
			dir := t.TempDir()
			writeMigration(t, dir, "001_init.sql", adoptInit)
			if tc.extra != "" {
				writeMigration(t, dir, "002_data.sql", tc.extra)
			}
			err := RunMigrations(context.Background(), pool, dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "reviewed baseline") {
				t.Fatalf("expected rejection naming %q, got %v", tc.want, err)
			}
			if got := migrationTestInt(t, pool, "SELECT quantity FROM stock"); got != 42 {
				t.Fatal("business data changed")
			}
			if got := migrationTestInt(t, pool, "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename = '"+migrationTable+"'"); got != 0 {
				t.Fatal("rejected database was given a migration ledger")
			}
		})
	}
}
