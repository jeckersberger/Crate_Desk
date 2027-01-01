package database

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Releases before the migration ledger existed left databases without a history.
// adoptBaseline identifies the release step such a database is at: it replays the
// migrations in an empty helper database and compares the structure after every step.
// Only an unambiguous match is accepted; business data is never read or changed.
func adoptBaseline(ctx context.Context, tx pgx.Tx, pool *pgxpool.Pool, schema string, migrations []migration) (int, error) {
	actual, err := readStructure(ctx, tx)
	if err != nil {
		return 0, err
	}
	var matches []structureMatch
	closest := structureMatch{differences: []string{"no migration applied"}}
	err = replayMigrations(ctx, pool, schema, migrations, func(step int, expected structure) {
		m := compareStructure(actual, expected)
		m.step = step
		if len(m.differences) == 0 {
			matches = append(matches, m)
		}
		if closest.step == 0 || len(m.differences) < len(closest.differences) {
			closest = m
		}
	})
	if err != nil {
		return 0, err
	}
	match, err := chooseMatch(matches, closest, schema, migrations)
	if err != nil {
		return 0, err
	}
	for _, c := range match.relax {
		sql := "ALTER TABLE " + pgx.Identifier{schema, c.table}.Sanitize() + " ALTER COLUMN " + pgx.Identifier{c.column}.Sanitize() + " DROP NOT NULL"
		if _, err := tx.Exec(ctx, sql); err != nil {
			return 0, fmt.Errorf("database: align column %s.%s: %w", c.table, c.column, err)
		}
	}
	return match.step, nil
}

type structureItem struct {
	key, table, column string
	notNull            bool
}

type structure map[string]structureItem

type structureMatch struct {
	step        int
	differences []string
	// relax lists columns that are stricter than the release step. Dropping NOT NULL loses nothing.
	relax []structureItem
}

func compareStructure(actual, expected structure) structureMatch {
	var m structureMatch
	for key, want := range expected {
		have, ok := actual[key]
		switch {
		case !ok:
			m.differences = append(m.differences, "missing "+key)
		case want.notNull && !have.notNull:
			m.differences = append(m.differences, "nullable "+key)
		case have.notNull && !want.notNull:
			m.relax = append(m.relax, have)
		}
	}
	for key := range actual {
		if _, ok := expected[key]; !ok {
			m.differences = append(m.differences, "unexpected "+key)
		}
	}
	return m
}

func chooseMatch(matches []structureMatch, closest structureMatch, schema string, migrations []migration) (structureMatch, error) {
	var exact []structureMatch
	for _, m := range matches {
		if len(m.relax) == 0 {
			exact = append(exact, m)
		}
	}
	if len(exact) > 0 {
		matches = exact
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		const shown = 5
		differences := closest.differences
		if len(differences) > shown {
			differences = append(append([]string{}, differences[:shown]...), fmt.Sprintf("and %d more", len(closest.differences)-shown))
		}
		return structureMatch{}, fmt.Errorf("database: schema %q contains objects without migration history and matches no known release (closest: %s; %s); reconcile the schema and data before adopting a reviewed baseline",
			schema, migrations[max(closest.step, 1)-1].name, strings.Join(differences, "; "))
	default:
		return structureMatch{}, fmt.Errorf("database: schema %q has no migration history and matches several releases (%s and %s); a reviewed baseline is required",
			schema, migrations[matches[0].step-1].name, migrations[matches[1].step-1].name)
	}
}

// replayMigrations applies the migrations to a temporary database and reports the structure after each step.
func replayMigrations(ctx context.Context, pool *pgxpool.Pool, schema string, migrations []migration, report func(int, structure)) error {
	cfg := pool.Config().ConnConfig
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("database: connect for baseline check: %w", err)
	}
	name := "cratedesk_baseline_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	helper := pgx.Identifier{name}.Sanitize()
	defer func() {
		// Slow disks need a while to remove the files; an aborted removal would leave the helper behind.
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, _ = admin.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+helper+" WITH (FORCE)")
		_ = admin.Close(cleanupCtx)
	}()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+helper); err != nil {
		return fmt.Errorf("database: schema %q has no migration history and the helper database for a reviewed baseline cannot be created: %w", schema, err)
	}
	helperCfg := cfg.Copy()
	helperCfg.Database = name
	conn, err := pgx.ConnectConfig(ctx, helperCfg)
	if err != nil {
		return fmt.Errorf("database: connect to baseline helper: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+quoted+"; SET search_path TO "+quoted+"; SET standard_conforming_strings = on"); err != nil {
		return fmt.Errorf("database: prepare baseline helper: %w", err)
	}
	for i, m := range migrations {
		if _, err := conn.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("database: schema without migration history needs a reviewed baseline, replaying %s failed: %w", m.name, err)
		}
		expected, err := readStructure(ctx, conn)
		if err != nil {
			return err
		}
		report(i+1, expected)
	}
	return nil
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func readStructure(ctx context.Context, q querier) (structure, error) {
	rows, err := q.Query(ctx, structureSQL, migrationTable)
	if err != nil {
		return nil, fmt.Errorf("database: inspect structure: %w", err)
	}
	defer rows.Close()
	result := structure{}
	for rows.Next() {
		var item structureItem
		if err := rows.Scan(&item.key, &item.table, &item.column, &item.notNull); err != nil {
			return nil, fmt.Errorf("database: read structure: %w", err)
		}
		result[item.key] = item
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("database: read structure: %w", err)
	}
	return result, nil
}

// Objects owned by extensions are ignored, like in requireEmptySchema.
const structureSQL = `
WITH n AS (SELECT oid FROM pg_namespace WHERE nspname = current_schema()),
r AS (
	SELECT c.* FROM pg_class c JOIN n ON c.relnamespace = n.oid
	WHERE c.relname NOT IN ($1::text, $1::text || '_pkey', $1::text || '_name_key')
	AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')
)
SELECT 'column ' || r.relname || '.' || a.attname || ' ' || format_type(a.atttypid, a.atttypmod)
	|| COALESCE(' default ' || pg_get_expr(d.adbin, d.adrelid), '') || CASE WHEN a.attgenerated <> '' THEN ' generated' ELSE '' END
	|| CASE WHEN a.attidentity <> '' THEN ' identity' ELSE '' END,
	r.relname::text, a.attname::text, a.attnotnull
FROM r JOIN pg_attribute a ON a.attrelid = r.oid AND a.attnum > 0 AND NOT a.attisdropped
LEFT JOIN pg_attrdef d ON d.adrelid = r.oid AND d.adnum = a.attnum WHERE r.relkind IN ('r', 'p')
UNION ALL SELECT 'constraint ' || r.relname || '.' || k.conname || ' ' || pg_get_constraintdef(k.oid), '', '', false
FROM r JOIN pg_constraint k ON k.conrelid = r.oid WHERE k.contype <> 'n'
UNION ALL SELECT 'index ' || pg_get_indexdef(r.oid), '', '', false FROM r WHERE relkind IN ('i', 'I')
UNION ALL SELECT 'trigger ' || r.relname || ' ' || pg_get_triggerdef(t.oid), '', '', false
FROM r JOIN pg_trigger t ON t.tgrelid = r.oid AND NOT t.tgisinternal
UNION ALL SELECT 'view ' || relname || ' ' || pg_get_viewdef(r.oid), '', '', false FROM r WHERE relkind IN ('v', 'm')
UNION ALL SELECT 'sequence ' || relname, '', '', false FROM r WHERE relkind = 'S'
UNION ALL SELECT 'foreign table ' || relname, '', '', false FROM r WHERE relkind = 'f'
UNION ALL SELECT 'function ' || p.proname || ' ' || md5(pg_get_functiondef(p.oid)), '', '', false
FROM pg_proc p JOIN n ON p.pronamespace = n.oid WHERE p.prokind IN ('f', 'p')
AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')
UNION ALL SELECT 'type ' || t.typname || ' ' || COALESCE((SELECT string_agg(enumlabel, ',' ORDER BY enumsortorder) FROM pg_enum WHERE enumtypid = t.oid), format_type(t.typbasetype, t.typtypmod)), '', '', false
FROM pg_type t JOIN n ON t.typnamespace = n.oid WHERE t.typtype IN ('e', 'd')
AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype = 'e')`
