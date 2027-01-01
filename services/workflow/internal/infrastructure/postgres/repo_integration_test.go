package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

var migrationsDir = filepath.Join("..", "..", "..", "migrations")

// testPool opens a pool on a throwaway schema. Migrations are not yet applied.
func testPool(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"workflow_" + uuid.New().String()[:8]}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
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
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return ctx, pool
}

func start(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenant uuid.UUID, steps ...domain.WorkflowStep) *domain.WorkflowInstance {
	t.Helper()
	def := &domain.WorkflowDefinition{ID: uuid.New(), TenantID: tenant, Name: "Rücknahme", Description: "Nach der Show", Steps: steps, IsActive: true}
	if err := NewDefinitionRepo(pool).Create(ctx, def); err != nil {
		t.Fatal(err)
	}
	inst := &domain.WorkflowInstance{ID: uuid.New(), DefinitionID: def.ID, TenantID: tenant, Steps: def.Steps, Status: domain.StatusActive, Revision: 1, ReferenceLabel: "Stadtfest"}
	if err := NewInstanceRepo(pool).Create(ctx, inst, domain.NewAction(0, domain.ActionStarted, "", actor)); err != nil {
		t.Fatal(err)
	}
	return inst
}

var actor = domain.Actor{ID: uuid.New(), Name: "leitung@example.invalid"}

func TestWorkflowLifecycleAndTenantIsolation(t *testing.T) {
	ctx, pool := testPool(t)
	for range 2 { // applying again must be a no-op
		if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
			t.Fatal(err)
		}
	}
	defs, instances := NewDefinitionRepo(pool), NewInstanceRepo(pool)
	tenant, foreign, recipient := uuid.New(), uuid.New(), uuid.New()
	inst := start(t, ctx, pool, tenant, domain.WorkflowStep{Name: "Zählen"}, domain.WorkflowStep{Name: "Prüfen", Description: "Kabel", NotifyUserID: &recipient, NotifyUserName: "Alex"})

	def, err := defs.GetByID(ctx, inst.DefinitionID, tenant)
	if err != nil || def.InstanceCount != 1 || len(def.Steps) != 2 || *def.Steps[1].NotifyUserID != recipient {
		t.Fatalf("definition %+v, %v", def, err)
	}
	def.Name, def.IsActive, def.Steps = "Rücknahme neu", false, def.Steps[:1]
	if err = defs.Update(ctx, def); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		current, err := instances.GetByID(ctx, inst.ID, tenant)
		if err != nil || len(current.Steps) != 2 {
			t.Fatalf("running instance lost its steps: %+v, %v", current, err)
		}
		action, err := current.Apply(domain.ActionComplete, "ok", actor, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err = instances.Update(ctx, current, action); err != nil {
			t.Fatal(err)
		}
	}
	if err = instances.AddAction(ctx, inst.ID, tenant, domain.NewAction(1, domain.ActionNotified, "Alex", actor)); err != nil {
		t.Fatal(err)
	}
	final, err := instances.GetByID(ctx, inst.ID, tenant)
	if err != nil || final.Status != domain.StatusCompleted || final.CompletedAt == nil || final.Revision != 3 || final.DefinitionName != "Rücknahme neu" ||
		len(final.Actions) != 4 || final.Actions[0].Action != domain.ActionStarted || final.Actions[2].Step != 1 || final.Actions[2].Comment != "ok" || final.Actions[2].PerformedByName != actor.Name {
		t.Fatalf("final %+v, %v", final, err)
	}

	// Another tenant can neither read nor change anything.
	if _, err = defs.GetByID(ctx, def.ID, foreign); !errors.Is(err, domain.ErrDefinitionNotFound) {
		t.Errorf("read foreign definition: %v", err)
	}
	stolen := *def
	stolen.TenantID = foreign
	if err = defs.Update(ctx, &stolen); !errors.Is(err, domain.ErrDefinitionNotFound) {
		t.Errorf("updated foreign definition: %v", err)
	}
	if _, err = instances.GetByID(ctx, inst.ID, foreign); !errors.Is(err, domain.ErrInstanceNotFound) {
		t.Errorf("read foreign instance: %v", err)
	}
	hijacked := *final
	hijacked.TenantID = foreign
	if err = instances.Update(ctx, &hijacked, domain.NewAction(0, domain.ActionCancel, "", actor)); !errors.Is(err, domain.ErrRevisionConflict) {
		t.Errorf("updated foreign instance: %v", err)
	}
	if err = instances.AddAction(ctx, inst.ID, foreign, domain.NewAction(0, domain.ActionNotified, "", actor)); !errors.Is(err, domain.ErrInstanceNotFound) {
		t.Errorf("wrote foreign history: %v", err)
	}
	completed, active := domain.StatusCompleted, domain.StatusActive
	for _, tt := range []struct {
		tenant uuid.UUID
		filter domain.InstanceFilter
		want   int64
	}{
		{tenant, domain.InstanceFilter{Status: &completed, DefinitionID: &def.ID}, 1},
		{tenant, domain.InstanceFilter{Status: &active}, 0},
		{tenant, domain.InstanceFilter{ReferenceID: &foreign}, 0},
		{foreign, domain.InstanceFilter{}, 0},
	} {
		tt.filter.Page, tt.filter.PerPage = 1, 20
		items, total, err := instances.List(ctx, tt.tenant, tt.filter)
		if err != nil || total != tt.want || int64(len(items)) != tt.want {
			t.Errorf("list %+v: %d items, total %d, %v", tt.filter, len(items), total, err)
		}
	}
	if items, total, err := defs.List(ctx, foreign, domain.DefinitionFilter{Page: 1, PerPage: 20}); err != nil || total != 0 || len(items) != 0 {
		t.Errorf("foreign tenant lists definitions: %d, %v", total, err)
	}
}

func TestConcurrentCompletionCountsOnce(t *testing.T) {
	ctx, pool := testPool(t)
	if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	instances, tenant := NewInstanceRepo(pool), uuid.New()
	inst := start(t, ctx, pool, tenant, domain.WorkflowStep{Name: "A"}, domain.WorkflowStep{Name: "B"}, domain.WorkflowStep{Name: "C"})
	results := make(chan error, 6)
	// Everyone has read the same step before the first one writes.
	var workers sync.WaitGroup
	begin := make(chan struct{})
	for range cap(results) {
		current, err := instances.GetByID(ctx, inst.ID, tenant)
		if err != nil {
			t.Fatal(err)
		}
		action, err := current.Apply(domain.ActionComplete, "", actor, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		workers.Add(1)
		go func() { defer workers.Done(); <-begin; results <- instances.Update(ctx, current, action) }()
	}
	close(begin)
	workers.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, domain.ErrRevisionConflict) {
			t.Fatal(err)
		}
	}
	final, err := instances.GetByID(ctx, inst.ID, tenant)
	if err != nil || accepted != 1 || final.CurrentStep != 1 || len(final.Actions) != 2 {
		t.Fatalf("accepted %d, %+v, %v", accepted, final, err)
	}
}

// Data written by the first schema version must survive the upgrade.
func TestMigrationKeepsExistingRows(t *testing.T) {
	ctx, pool := testPool(t)
	initial, err := os.ReadFile(filepath.Join(migrationsDir, "001_initial.sql"))
	if err != nil {
		t.Fatal(err)
	}
	old := t.TempDir()
	if err = os.WriteFile(filepath.Join(old, "001_initial.sql"), initial, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = database.RunMigrations(ctx, pool, old); err != nil {
		t.Fatal(err)
	}
	tenant, def, broken := uuid.New(), uuid.New(), uuid.New()
	if _, err = pool.Exec(ctx, `INSERT INTO workflow_definitions (id, tenant_id, name, steps, is_active) VALUES
		($1, $3, 'Alt', '[{"name":"Rechnung","assignee":"system"},{"name":"","assignee":"manager"},"kaputt"]', NULL),
		($2, $3, 'Kaputt', '{"a":1}', TRUE)`, def, broken, tenant); err != nil {
		t.Fatal(err)
	}
	ids := map[string]uuid.UUID{}
	for _, status := range []string{"pending", "active", "escalated", "approved", "rejected"} {
		ids[status] = uuid.New()
		if _, err = pool.Exec(ctx, `INSERT INTO workflow_instances (id, definition_id, tenant_id, current_step, status) VALUES ($1, $2, $3, 1, $4)`, ids[status], def, tenant, status); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = pool.Exec(ctx, `INSERT INTO workflow_actions (instance_id, step, action) VALUES ($1, 0, 'approve')`, ids["approved"]); err != nil {
		t.Fatal(err)
	}
	if err = database.RunMigrations(ctx, pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	d, err := NewDefinitionRepo(pool).GetByID(ctx, def, tenant)
	if err != nil || !d.IsActive || len(d.Steps) != 3 || d.Steps[0].Name != "Rechnung" || d.Steps[1].Name != "Schritt 2" || d.Steps[1].Description != "Zuständig: Leitung" || d.Steps[2].Name != "Schritt 3" {
		t.Fatalf("definition %+v, %v", d, err)
	}
	if d, err = NewDefinitionRepo(pool).GetByID(ctx, broken, tenant); err != nil || len(d.Steps) != 0 {
		t.Fatalf("broken definition %+v, %v", d, err)
	}
	for status, want := range map[string]string{"pending": "active", "active": "active", "escalated": "active", "approved": "completed", "rejected": "rejected"} {
		inst, err := NewInstanceRepo(pool).GetByID(ctx, ids[status], tenant)
		if err != nil || inst.Status != want || inst.CurrentStep != 1 || len(inst.Steps) != 3 || inst.Revision != 1 {
			t.Fatalf("%s: %+v, %v", status, inst, err)
		}
		if status == "approved" && (len(inst.Actions) != 1 || inst.Actions[0].Action != "approve") {
			t.Fatalf("history lost: %+v", inst.Actions)
		}
	}
}
