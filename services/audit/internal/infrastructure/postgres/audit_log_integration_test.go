package postgres

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/application"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/domain"
)

func auditPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "audit_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for range 2 { // the second run must find everything applied
		if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func request(action, entity string) application.AppendRequest {
	id := uuid.New()
	return application.AppendRequest{ID: uuid.New(), Action: action, EntityType: entity, EntityID: &id, Details: map[string]string{"label": "=Größe", "status": "draft"}, OccurredAt: time.Now()}
}

func TestChainStaysValidUnderConcurrencyAndDetectsTampering(t *testing.T) {
	ctx, pool := context.Background(), auditPool(t)
	service := application.NewAuditLogService(NewAuditLogRepo(pool), zerolog.Nop())
	tenant, foreign, user := uuid.New(), uuid.New(), uuid.New()

	var group sync.WaitGroup
	for range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := service.Append(ctx, tenant, user, request("create", "project")); err != nil {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	repeated := request("update", "invoice")
	for range 2 {
		if err := service.Append(ctx, tenant, user, repeated); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Append(ctx, foreign, user, request("delete", "project")); err != nil {
		t.Fatal(err)
	}
	result, err := service.Verify(ctx, tenant)
	if err != nil || !result.Valid || result.TotalChecked != 21 {
		t.Fatalf("expected 21 valid entries, got %+v %v", result, err)
	}

	if _, err := pool.Exec(ctx, `UPDATE audit_logs SET action = 'x'`); err == nil {
		t.Fatal("the table must reject updates")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_logs`); err == nil {
		t.Fatal("the table must reject deletes")
	}
	// Somebody with full database access changes one row.
	if _, err := pool.Exec(ctx, `ALTER TABLE audit_logs DISABLE TRIGGER audit_logs_append_only`); err != nil {
		t.Fatal(err)
	}
	var changed int64
	if err := pool.QueryRow(ctx, `UPDATE audit_logs SET event_payload = '{"label":"Anderes"}' WHERE sequence_number =
		(SELECT sequence_number FROM audit_logs WHERE tenant_id = $1 ORDER BY sequence_number LIMIT 1 OFFSET 5) RETURNING sequence_number`, tenant).Scan(&changed); err != nil {
		t.Fatal(err)
	}
	result, err = service.Verify(ctx, tenant)
	if err != nil || result.Valid || result.FirstBroken == nil || *result.FirstBroken != changed {
		t.Fatalf("the change at %d was not found: %+v %v", changed, result, err)
	}
	if result, err = service.Verify(ctx, foreign); err != nil || !result.Valid || result.TotalChecked != 1 {
		t.Fatalf("the chain of the other tenant is independent: %+v %v", result, err)
	}
}

func TestListFiltersPagesAndIsolatesTenants(t *testing.T) {
	ctx, pool := context.Background(), auditPool(t)
	repo := NewAuditLogRepo(pool)
	service := application.NewAuditLogService(repo, zerolog.Nop())
	tenant, foreign, user := uuid.New(), uuid.New(), uuid.New()
	for _, entry := range []struct {
		tenant         uuid.UUID
		action, entity string
	}{{tenant, "create", "project"}, {tenant, "update", "project"}, {tenant, "create", "invoice"}, {foreign, "create", "project"}} {
		if err := service.Append(ctx, entry.tenant, user, request(entry.action, entry.entity)); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := service.List(ctx, tenant, domain.AuditLogFilter{EntityType: "project", UserID: &user, From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Page: 1, PerPage: 1})
	if err != nil || total != 2 || len(items) != 1 || items[0].Action != "update" || items[0].Details["label"] != "=Größe" {
		t.Fatalf("unexpected page: total=%d items=%+v err=%v", total, items, err)
	}
	if _, total, _ = service.List(ctx, tenant, domain.AuditLogFilter{To: time.Now().Add(-time.Hour)}); total != 0 {
		t.Fatalf("the end of the period was ignored: %d", total)
	}
	if _, err := repo.GetByID(ctx, items[0].ID, foreign); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("a foreign tenant must not read the entry: %v", err)
	}
	var file bytes.Buffer
	if err := service.ExportCSV(ctx, tenant, domain.AuditLogFilter{EntityType: "invoice"}, &file); err != nil {
		t.Fatal(err)
	}
	if text := file.String(); strings.Count(text, "\n") != 2 || !strings.Contains(text, "'=Größe") {
		t.Fatalf("unexpected export: %s", text)
	}
}
