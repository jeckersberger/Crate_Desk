package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMigration(t *testing.T, dir, name, sql string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(sql), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestReadMigrationsOrdersVersionsAndExcludesDown(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"010_last.sql", "2_second.up.sql", "001_first.sql", "001_first.down.sql", "010_last.DOWN.SQL", "README.txt"} {
		writeMigration(t, dir, name, "SELECT 1;\n")
	}
	migrations, err := readMigrations(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) != 3 || migrations[0].version != 1 || migrations[1].version != 2 || migrations[2].version != 10 {
		t.Fatalf("unexpected forward migration order: %+v", migrations)
	}
}

func TestReadMigrationsRejectsInvalidSequences(t *testing.T) {
	cases := map[string][]string{
		"duplicate versions": {"1_first.sql", "001_second.up.sql"},
		"unnumbered file":    {"init.sql"},
		"zero version":       {"000_init.sql"},
		"overflow":           {"999999999999999999999999_init.sql"},
		"only rollback":      {"001_init.down.sql"},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range files {
				writeMigration(t, dir, file, "SELECT 1;")
			}
			if _, err := readMigrations(dir); err == nil {
				t.Fatal("expected invalid migration sequence to fail")
			}
		})
	}
}

func TestReadMigrationsNormalizesGitLineEndings(t *testing.T) {
	dir := t.TempDir()
	writeMigration(t, dir, "001_init.sql", "SELECT 1;\nSELECT 2;\n")
	unix, err := readMigrations(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeMigration(t, dir, "001_init.sql", "SELECT 1;\r\nSELECT 2;\r\n")
	windows, err := readMigrations(dir)
	if err != nil {
		t.Fatal(err)
	}
	if unix[0].checksum != windows[0].checksum {
		t.Fatal("Git line ending conversion must not alter the checksum")
	}
}

func repositoryMigrationDirs(t *testing.T) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join("..", "..", "..", "services", "*", "migrations"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("locate repository migrations: %v (found %d)", err, len(dirs))
	}
	return dirs
}

func TestRepositoryMigrationSequences(t *testing.T) {
	for _, dir := range repositoryMigrationDirs(t) {
		t.Run(filepath.Base(filepath.Dir(dir)), func(t *testing.T) {
			migrations, err := readMigrations(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range migrations {
				if strings.HasSuffix(m.name, ".down.sql") {
					t.Fatalf("rollback included: %s", m.name)
				}
			}
		})
	}
}

func TestMigrationSQLKeepsTransactionControlInRunner(t *testing.T) {
	for _, sql := range []string{
		"CREATE TABLE example(id int); COMMIT;",
		"/* before /* nested */ after */ BEGIN; SELECT 1; END;",
		"SELECT '-- COMMIT'; -- harmless comment\nROLLBACK;",
		"SELECT 'backslash\\'; COMMIT; -- closing quote '",
		"SET search_path = public;",
		"PREPARE TRANSACTION 'test';",
	} {
		if err := validateMigrationSQL(sql); err == nil {
			t.Errorf("expected rejection: %s", sql)
		}
	}
	for _, sql := range []string{
		"DO $$ BEGIN RAISE NOTICE 'example'; END; $$;",
		"CREATE FUNCTION example() RETURNS int AS $body$ BEGIN RETURN 1; END; $body$ LANGUAGE plpgsql;",
		"SELECT 'COMMIT; with ''quotes'''; SELECT 2;",
		`SELECT E'escaped\'; COMMIT; inside string'; SELECT 1;`,
		"CREATE TABLE \"COMMIT\"(\"END\" int);",
	} {
		if err := validateMigrationSQL(sql); err != nil {
			t.Errorf("valid PostgreSQL body rejected: %v", err)
		}
	}
}
