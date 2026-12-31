package database

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const migrationTable = "cratedesk_schema_migrations"

var migrationName = regexp.MustCompile(`(?i)^([0-9]+)_.+\.sql$`)

type migration struct {
	version  int64
	name     string
	sql      string
	checksum string
}

// RunMigrations applies numbered forward migrations once, in numeric order.
// The pending batch and its checksums commit atomically under a database/schema
// lock. Databases from releases without a ledger are adopted when their structure
// matches exactly one migration step; anything else requires a reviewed baseline.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool, migrationsDir string) error {
	migrations, err := readMigrations(migrationsDir)
	if err != nil {
		return err
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("database: begin migrations: %w", err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanupCtx)
	}()

	var schema string
	if err := tx.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		return fmt.Errorf("database: resolve migration schema: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('search_path', $1, true)", pgx.Identifier{schema}.Sanitize()); err != nil {
		return fmt.Errorf("database: pin migration schema: %w", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL standard_conforming_strings = on"); err != nil {
		return fmt.Errorf("database: configure migration SQL parsing: %w", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '60s'"); err != nil {
		return fmt.Errorf("database: configure migration lock: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext(current_database()), hashtext($1))", schema); err != nil {
		return fmt.Errorf("database: acquire migration lock: %w", err)
	}

	ledger := pgx.Identifier{schema, migrationTable}.Sanitize()
	if err := ensureMigrationLedger(ctx, tx, pool, schema, ledger, migrations); err != nil {
		return err
	}
	applied, err := checkMigrationHistory(ctx, tx, ledger, migrations)
	if err != nil {
		return err
	}
	if applied == 0 {
		if err := requireEmptySchema(ctx, tx, schema); err != nil {
			return err
		}
	}
	for _, m := range migrations[applied:] {
		if _, err := tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("database: apply migration %s: %w", m.name, err)
		}
		if err := recordMigration(ctx, tx, ledger, m); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("database: commit migrations: %w", err)
	}
	return nil
}

func readMigrations(dir string) ([]migration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("database: read migrations directory: %w", err)
	}
	var migrations []migration
	versions := make(map[int64]string)
	for _, entry := range entries {
		name := entry.Name()
		lower := strings.ToLower(name)
		if entry.IsDir() || !strings.HasSuffix(lower, ".sql") || strings.HasSuffix(lower, ".down.sql") {
			continue
		}
		parts := migrationName.FindStringSubmatch(name)
		if parts == nil || entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("database: invalid migration file %q: expected a numbered regular SQL file", name)
		}
		version, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("database: invalid migration version in %q", name)
		}
		if previous, exists := versions[version]; exists {
			return nil, fmt.Errorf("database: duplicate migration version %d: %s and %s", version, previous, name)
		}
		versions[version] = name
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("database: read migration %s: %w", name, err)
		}
		// Git checkouts on Windows and Linux must have identical checksums.
		sql := strings.ReplaceAll(string(content), "\r\n", "\n")
		if strings.TrimSpace(sql) == "" {
			return nil, fmt.Errorf("database: empty migration %s", name)
		}
		if err := validateMigrationSQL(sql); err != nil {
			return nil, fmt.Errorf("database: invalid migration %s: %w", name, err)
		}
		checksum := sha256.Sum256([]byte(sql))
		migrations = append(migrations, migration{version, name, sql, fmt.Sprintf("%x", checksum)})
	}
	if len(migrations) == 0 {
		return nil, fmt.Errorf("database: no forward migrations in %s", dir)
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].version < migrations[j].version })
	return migrations, nil
}

func ensureMigrationLedger(ctx context.Context, tx pgx.Tx, pool *pgxpool.Pool, schema, ledger string, migrations []migration) error {
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", ledger).Scan(&exists); err != nil {
		return fmt.Errorf("database: inspect migration ledger: %w", err)
	}
	if exists {
		return nil
	}
	occupied, err := schemaOccupied(ctx, tx, schema)
	if err != nil {
		return err
	}
	baseline := 0
	if occupied {
		if baseline, err = adoptBaseline(ctx, tx, pool, schema, migrations); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "CREATE TABLE "+ledger+` (
		version BIGINT PRIMARY KEY CHECK (version > 0),
		name TEXT NOT NULL UNIQUE,
		checksum TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`)
	if err != nil {
		return fmt.Errorf("database: create migration ledger: %w", err)
	}
	for _, m := range migrations[:baseline] {
		if err := recordMigration(ctx, tx, ledger, m); err != nil {
			return err
		}
	}
	return nil
}

func recordMigration(ctx context.Context, tx pgx.Tx, ledger string, m migration) error {
	if _, err := tx.Exec(ctx, "INSERT INTO "+ledger+" (version, name, checksum) VALUES ($1, $2, $3)", m.version, m.name, m.checksum); err != nil {
		return fmt.Errorf("database: record migration %s: %w", m.name, err)
	}
	return nil
}

func requireEmptySchema(ctx context.Context, tx pgx.Tx, schema string) error {
	occupied, err := schemaOccupied(ctx, tx, schema)
	if err != nil {
		return err
	}
	if occupied {
		return fmt.Errorf("database: schema %q contains objects without migration history; reconcile the schema and data before adopting a reviewed baseline", schema)
	}
	return nil
}

func schemaOccupied(ctx context.Context, tx pgx.Tx, schema string) (bool, error) {
	var occupied bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f', 'c')
		AND c.relname <> $2
		AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')
		UNION ALL
		SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = $1
		AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')
		UNION ALL
		SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE n.nspname = $1 AND t.typtype IN ('e', 'd')
		AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype = 'e')
	)`, schema, migrationTable).Scan(&occupied)
	if err != nil {
		return false, fmt.Errorf("database: inspect existing schema: %w", err)
	}
	return occupied, nil
}

func checkMigrationHistory(ctx context.Context, tx pgx.Tx, ledger string, migrations []migration) (int, error) {
	rows, err := tx.Query(ctx, "SELECT version, name, checksum FROM "+ledger+" ORDER BY version")
	if err != nil {
		return 0, fmt.Errorf("database: read migration history: %w", err)
	}
	defer rows.Close()
	applied := 0
	for rows.Next() {
		var version int64
		var name, checksum string
		if err := rows.Scan(&version, &name, &checksum); err != nil {
			return 0, fmt.Errorf("database: read migration record: %w", err)
		}
		if applied >= len(migrations) || version != migrations[applied].version || name != migrations[applied].name || checksum != migrations[applied].checksum {
			if applied >= len(migrations) {
				return 0, fmt.Errorf("database: migration history contains unexpected version %d (%s); applied migrations must be present and unchanged", version, name)
			}
			expected := migrations[applied]
			return 0, fmt.Errorf(
				"database: migration history mismatch: stored version=%d name=%q checksum=%q, expected version=%d name=%q checksum=%q; applied migrations must be present and unchanged",
				version, name, checksum, expected.version, expected.name, expected.checksum,
			)
		}
		applied++
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("database: read migration history: %w", err)
	}
	return applied, nil
}
