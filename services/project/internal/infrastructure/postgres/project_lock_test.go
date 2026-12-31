package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func testProjectDB(t *testing.T) (*ProjectRepo, *domain.Project) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL project locking test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "project_lock_" + uuid.New().String()[:8]
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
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
	repo := NewProjectRepo(pool)
	p := &domain.Project{ID: uuid.New(), TenantID: uuid.New(), Name: "Lock integration", ProjectNumber: "LOCK-1", Status: domain.ProjectStatusActive, Currency: "EUR", Color: "#ffffff"}
	if err := repo.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	return repo, p
}

func TestPostgresProjectLockSerializesWritesAndAllowsMVCCRead(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	locked, release := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		first <- repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
			if err := repo.UpdateStatus(txctx, p.ID, p.TenantID, domain.ProjectStatusCompleted); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	select {
	case <-locked:
	case err := <-first:
		t.Fatalf("first lock failed: %v", err)
	}
	readCtx, stopRead := context.WithTimeout(ctx, time.Second)
	visible, err := repo.GetByID(readCtx, p.ID, p.TenantID)
	stopRead()
	if err != nil || visible.Status != domain.ProjectStatusActive {
		close(release)
		t.Fatalf("normal GET blocked or saw uncommitted state: %v %+v", err, visible)
	}
	entered := make(chan struct{})
	second := make(chan error, 1)
	go func() {
		second <- repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
			close(entered)
			fresh, err := repo.GetByID(txctx, p.ID, p.TenantID)
			if err != nil {
				return err
			}
			if fresh.Status != domain.ProjectStatusCompleted {
				return errors.New("stale status after acquiring project lock")
			}
			fresh.Name = "Metadata after close"
			return repo.Update(txctx, fresh)
		})
	}()
	select {
	case <-entered:
		close(release)
		t.Fatal("second callback bypassed SQL row lock")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	final, err := repo.GetByID(ctx, p.ID, p.TenantID)
	if err != nil || final.Status != domain.ProjectStatusCompleted || final.Name != "Metadata after close" {
		t.Fatalf("lost lifecycle state: %+v %v", final, err)
	}
}

func TestPostgresProjectLockRollbackAndTenantIsolation(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx := context.Background()
	failure := errors.New("remote command or local commit failed")
	err := repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
		if err := repo.UpdateStatus(txctx, p.ID, p.TenantID, domain.ProjectStatusCompleted); err != nil {
			return err
		}
		if err := repo.Delete(txctx, p.ID, p.TenantID); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("callback failure lost: %v", err)
	}
	retained, err := repo.GetByID(ctx, p.ID, p.TenantID)
	if err != nil || retained.Status != domain.ProjectStatusActive {
		t.Fatalf("rollback failed: %+v %v", retained, err)
	}
	called := false
	err = repo.WithProjectLock(ctx, p.ID, uuid.New(), func(context.Context) error { called = true; return nil })
	if !apperrors.Is(err, apperrors.ErrNotFound) || called {
		t.Fatalf("cross-tenant lock reached mutation: %v", err)
	}
	if err := repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error { return repo.Delete(txctx, p.ID, p.TenantID) }); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetByID(ctx, p.ID, p.TenantID); !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("successful delete did not commit")
	}
}

func TestPostgresProjectLegacyMaterialPreservedAndTenantIsolated(t *testing.T) {
	for _, kind := range []string{"project_equipment", "reservations", "packlist_items"} {
		t.Run(kind, func(t *testing.T) {
			repo, p := testProjectDB(t)
			ctx := context.Background()
			other := *p
			other.ID, other.TenantID = uuid.New(), uuid.New()
			if err := repo.Create(ctx, &other); err != nil {
				t.Fatal(err)
			}
			packlistID := uuid.New()
			if _, err := repo.pool.Exec(ctx, `INSERT INTO packlists(id,project_id,tenant_id,name) VALUES($1,$2,$3,'Empty metadata')`, packlistID, p.ID, p.TenantID); err != nil {
				t.Fatal(err)
			}
			guard := func(txctx context.Context) error {
				return repo.RequireLegacyMaterialReconciled(txctx, p.ID, p.TenantID)
			}
			if err := repo.WithProjectLock(ctx, p.ID, p.TenantID, guard); err != nil {
				t.Fatalf("empty container blocked: %v", err)
			}
			var err error
			switch kind {
			case "project_equipment":
				_, err = repo.pool.Exec(ctx, `INSERT INTO project_equipment(project_id,equipment_id) VALUES($1,$2)`, p.ID, uuid.New())
			case "reservations":
				_, err = repo.pool.Exec(ctx, `INSERT INTO reservations(project_id,tenant_id,equipment_id,start_date,end_date,status) VALUES($1,$2,$3,'2030-01-01','2030-01-02','cancelled')`, p.ID, p.TenantID, uuid.New())
			case "packlist_items":
				_, err = repo.pool.Exec(ctx, `INSERT INTO packlist_items(packlist_id,equipment_id) VALUES($1,$2)`, packlistID, uuid.New())
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, deleting := range []bool{false, true} {
				err = repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
					if err := guard(txctx); err != nil {
						return err
					}
					if deleting {
						return repo.Delete(txctx, p.ID, p.TenantID)
					}
					return repo.UpdateStatus(txctx, p.ID, p.TenantID, domain.ProjectStatusCompleted)
				})
				if !apperrors.Is(err, apperrors.ErrConflict) {
					t.Fatalf("legacy material accepted: %v", err)
				}
			}
			retained, err := repo.GetByID(ctx, p.ID, p.TenantID)
			if err != nil || retained.Status != domain.ProjectStatusActive {
				t.Fatalf("project changed: %+v %v", retained, err)
			}
			var count int
			if err := repo.pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{kind}.Sanitize()).Scan(&count); err != nil || count != 1 {
				t.Fatalf("history lost: %d %v", count, err)
			}
			if err := repo.WithProjectLock(ctx, other.ID, other.TenantID, func(txctx context.Context) error {
				return repo.RequireLegacyMaterialReconciled(txctx, other.ID, other.TenantID)
			}); err != nil {
				t.Fatalf("other tenant blocked: %v", err)
			}
			if err := repo.WithProjectLock(ctx, p.ID, other.TenantID, guard); !apperrors.Is(err, apperrors.ErrNotFound) {
				t.Fatalf("wrong tenant reached guard: %v", err)
			}
			if err := guard(ctx); err == nil {
				t.Fatal("unguarded transaction accepted")
			}
		})
	}
}

func TestPostgresProjectLegacyGuardSerializesPacklistInsertWithDelete(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	packlistID := uuid.New()
	if _, err := repo.pool.Exec(ctx, `INSERT INTO packlists(id,project_id,tenant_id,name) VALUES($1,$2,$3,'Empty')`, packlistID, p.ID, p.TenantID); err != nil {
		t.Fatal(err)
	}
	locked, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
			if err := repo.RequireLegacyMaterialReconciled(txctx, p.ID, p.TenantID); err != nil {
				return err
			}
			close(locked)
			<-release
			return repo.Delete(txctx, p.ID, p.TenantID)
		})
	}()
	select {
	case <-locked:
	case err := <-done:
		t.Fatalf("lock: %v", err)
	}
	inserted := make(chan error, 1)
	go func() {
		_, err := repo.pool.Exec(ctx, `INSERT INTO packlist_items(packlist_id,equipment_id) VALUES($1,$2)`, packlistID, uuid.New())
		inserted <- err
	}()
	select {
	case err := <-inserted:
		close(release)
		<-done
		t.Fatalf("insert bypassed packlist lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var pgerr *pgconn.PgError
	if err := <-inserted; !errors.As(err, &pgerr) || pgerr.Code != "23503" {
		t.Fatalf("waiting insert did not fail FK after delete: %v", err)
	}
}
