package postgres

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// 003 und 004 müssen auch auf Daten laufen, die der bisherige Dienst ungeprüft angenommen hat.
func TestMigrationKeepsExistingData(t *testing.T) {
	pool, ctx := testPool(t), context.Background()
	source := filepath.Join("..", "..", "..", "migrations")
	older := t.TempDir()
	for _, pattern := range []string{"001_*.sql", "002_*.sql"} {
		files, err := filepath.Glob(filepath.Join(source, pattern))
		if err != nil || len(files) != 1 {
			t.Fatalf("%s: %v %v", pattern, files, err)
		}
		content, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(older, filepath.Base(files[0])), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(ctx, pool, older); err != nil {
		t.Fatal(err)
	}

	tenant, equipment := uuid.New(), uuid.New()
	plan, broken, repair, done, check := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// 22:00 UTC am 30. Juni ist die lokale Mitternacht des gewählten 1. Juli.
	exec(`INSERT INTO maintenance_schedules (id, tenant_id, equipment_id, name, interval_days, next_due_at) VALUES
		($1, $3, $4, 'Plan', 90, '2026-06-30T22:00:00Z'), ($2, $3, $4, 'Kaputt', -5, '2026-01-01T00:00:00Z')`, plan, broken, tenant, equipment)
	exec(`INSERT INTO maintenance_tasks (id, tenant_id, schedule_id, equipment_id, title, status, priority, cost) VALUES
		($1, $3, NULL, $4, 'Reparatur', 'open', 'normal', 1234), ($2, $3, $5, $4, 'Fertig', 'completed', 'high', NULL)`, repair, done, tenant, equipment, plan)
	exec(`INSERT INTO echeck_records (id, tenant_id, equipment_id, check_date, result) VALUES ($1, $2, $3, '2026-01-02', 'passed')`, check, tenant, equipment)

	if err := database.RunMigrations(ctx, pool, source); err != nil {
		t.Fatal(err)
	}

	schedules, tasks := NewScheduleRepo(pool), NewTaskRepo(pool)
	if s, err := schedules.GetByID(ctx, plan, tenant); err != nil || s.NextDueAt != "2026-07-01" || !s.IsActive || s.Checklist == nil {
		t.Errorf("Plan %+v, %v", s, err)
	}
	if s, err := schedules.GetByID(ctx, broken, tenant); err != nil || s.IsActive || s.IntervalDays != 365 {
		t.Errorf("ungültiger Plan %+v, %v", s, err)
	}
	if task, err := tasks.GetByID(ctx, repair, tenant); err != nil || task.Status != "pending" || task.Priority != "medium" || task.TaskType != domain.TaskTypeRepair || task.Cost != 1234 {
		t.Errorf("Reparatur %+v, %v", task, err)
	}
	if task, err := tasks.GetByID(ctx, done, tenant); err != nil || task.CompletedAt == nil || task.TaskType != domain.TaskTypeMaintenance {
		t.Errorf("Abgeschlossen %+v, %v", task, err)
	}
	records, total, err := NewECheckRepo(pool).List(ctx, tenant, domain.ECheckFilter{})
	if err != nil || total != 1 || records[0].CheckDate != "2026-01-02" || records[0].VisualInspectionOK != nil {
		t.Errorf("E-Check %+v, %d, %v", records, total, err)
	}
	// Bestehende Reparaturen erscheinen als „Noch nicht gesperrt“, gesperrt wird nichts von selbst.
	locks, err := NewHoldRepo(pool).List(ctx, tenant, nil)
	if err != nil || len(locks) != 1 || locks[0].ReferenceID != repair || !locks[0].Needed || locks[0].Active {
		t.Errorf("Sperren %+v, %v", locks, err)
	}
}
