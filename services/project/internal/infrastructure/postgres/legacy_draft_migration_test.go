package postgres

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
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

func TestPostgresLegacyDraftMigrationPreservesProjectData(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "project_draft_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	migrations := filepath.Join("..", "..", "..", "migrations")
	prior := t.TempDir()
	entries, err := os.ReadDir(migrations)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") || entry.Name() >= "006_" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(migrations, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(prior, entry.Name()), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = database.RunMigrations(ctx, pool, prior); err != nil {
		t.Fatal(err)
	}
	tenant := uuid.New()
	draftID := uuid.New()
	statuses := []any{"draft", "inquiry", "offer_sent", "confirmed", "in_preparation", "active", "completed", "invoiced", "archived", "cancelled", nil, "DRAFT", " draft ", "draft"}
	for index, status := range statuses {
		id := uuid.New()
		owner := tenant
		if index == 0 {
			id = draftID
		}
		if index == len(statuses)-1 {
			owner = uuid.New()
		}
		_, err = pool.Exec(ctx, `INSERT INTO projects(id,tenant_id,name,project_number,status,description,notes,budget,created_at,updated_at) VALUES($1,$2,'Migration fixture','MIGRATION',$3,'Preserve description','Preserve notes',12345,'2020-01-02T03:04:05Z','2021-02-03T04:05:06Z')`, id, owner, status)
		if err != nil {
			t.Fatal(err)
		}
	}
	// Snapshot every column, including timestamps and tenant ownership, before the
	// genuine pending migration is applied by the production checksum runner.
	before := map[uuid.UUID]string{}
	rows, err := pool.Query(ctx, `SELECT id, CASE WHEN status='draft' THEN jsonb_set(to_jsonb(p),'{status}','"inquiry"'::jsonb) ELSE to_jsonb(p) END::text FROM projects p`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		var raw string
		if err = rows.Scan(&id, &raw); err != nil {
			t.Fatal(err)
		}
		before[id] = raw
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err = database.RunMigrations(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	assertRows := func() {
		t.Helper()
		// Columns of later migrations are empty for existing rows.
		rows, err := pool.Query(ctx, `SELECT id,(CASE WHEN COALESCE(quote_id::text,start_at::text,end_at::text,setup_at::text,teardown_at::text) IS NULL THEN to_jsonb(p)-ARRAY['quote_id','start_at','end_at','setup_at','teardown_at'] ELSE to_jsonb(p) END)::text FROM projects p`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		count := 0
		for rows.Next() {
			var id uuid.UUID
			var raw string
			if err = rows.Scan(&id, &raw); err != nil {
				t.Fatal(err)
			}
			if before[id] != raw {
				t.Fatalf("migration changed project fields beyond exact draft status for fixture %s", id)
			}
			count++
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		if count != len(before) {
			t.Fatal("project count changed")
		}
	}
	assertRows()
	if err = database.RunMigrations(ctx, pool, migrations); err != nil {
		t.Fatal(err)
	}
	assertRows()
	var version int
	var enabled string
	if err = pool.QueryRow(ctx, `SELECT max(version) FROM cratedesk_schema_migrations`).Scan(&version); err != nil || version < 6 {
		t.Fatalf("migration ledger: %d %v", version, err)
	}
	if err = pool.QueryRow(ctx, `SELECT tgenabled::text FROM pg_trigger WHERE tgrelid='projects'::regclass AND tgname='trg_projects_updated_at'`).Scan(&enabled); err != nil || enabled != "O" {
		t.Fatalf("update trigger not restored: %s %v", enabled, err)
	}
	repo := NewProjectRepo(pool)
	service := application.NewProjectService(repo, nil, nil, zerolog.Nop())
	if err = service.UpdateStatus(ctx, draftID, tenant, application.UpdateProjectStatusRequest{Status: domain.ProjectStatusOfferSent}); err != nil {
		t.Fatalf("normalized inquiry cannot advance: %v", err)
	}
	var status string
	var updated time.Time
	if err = pool.QueryRow(ctx, `SELECT status,updated_at FROM projects WHERE id=$1`, draftID).Scan(&status, &updated); err != nil || status != "offer_sent" || updated.Year() < 2022 {
		t.Fatalf("normal status write/time trigger broken: %s %v %v", status, updated, err)
	}
}
