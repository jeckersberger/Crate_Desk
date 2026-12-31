package httphandler_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

// TestMigrationOfExistingData hebt eine Datenbank vom eingecheckten Stand 007 auf den neuen Stand.
func TestMigrationOfExistingData(t *testing.T) {
	const migrations = "../../../migrations"
	ctx, pool, old := context.Background(), emptyPool(t), t.TempDir()
	for _, pattern := range []string{"00[1-7]_*.sql"} {
		files, err := filepath.Glob(filepath.Join(migrations, pattern))
		if err != nil || len(files) < 7 {
			t.Fatal(files, err)
		}
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(old, filepath.Base(file)), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := database.RunMigrations(ctx, pool, old); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	tenant := uuid.New()
	rates := map[string][2]int64{"Ohne": {0, 0}, "Kleinster": {1, 100}, "Euro": {35, 3500}, "Größter": {500, 50000}, "Cent": {3550, 3550}, "Grenze": {501, 501}}
	ids := map[string]uuid.UUID{}
	for name, rate := range rates {
		ids[name] = uuid.New()
		exec(`INSERT INTO crew_members (id, tenant_id, first_name, last_name, hourly_rate) VALUES ($1, $2, $3, 'Test', $4)`, ids[name], tenant, name, rate[0])
	}
	first, second, done := uuid.New(), uuid.New(), uuid.New()
	insert := `INSERT INTO time_entries (id, tenant_id, crew_member_id, check_in_time, check_out_time, break_minutes, notes, status) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	exec(insert, first, tenant, ids["Euro"], "2026-05-04T08:00:00Z", nil, 0, "Aufbau", "active")
	exec(insert, second, tenant, ids["Euro"], "2026-05-04T09:00:00Z", nil, nil, "Notiz: frei", "active")
	exec(insert, done, tenant, ids["Cent"], "2026-05-03T08:00:00Z", "2026-05-03T10:00:00Z", 15, "Abbau: Bühne links", "completed")

	// Der zweite Lauf entspricht einem Neustart des Dienstes und darf nichts erneut umrechnen.
	for range 2 {
		if err := database.RunMigrations(ctx, pool, migrations); err != nil {
			t.Fatal(err)
		}
		for name, rate := range rates {
			var got int64
			if err := pool.QueryRow(ctx, `SELECT hourly_rate FROM crew_members WHERE id = $1`, ids[name]).Scan(&got); err != nil || got != rate[1] {
				t.Errorf("%s: rate %d became %d, want %d (%v)", name, rate[0], got, rate[1], err)
			}
		}
	}

	row := func(id uuid.UUID) (status, activity, notes string, breakSeconds int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT status, COALESCE(activity, ''), COALESCE(notes, ''), break_seconds FROM time_entries WHERE id = $1`, id).Scan(&status, &activity, &notes, &breakSeconds); err != nil {
			t.Fatal(err)
		}
		return
	}
	if status, activity, notes, _ := row(first); status != "active" || activity != "Aufbau" || notes != "" {
		t.Errorf("earliest timer: %s %q %q", status, activity, notes)
	}
	if status, activity, notes, _ := row(second); status != "cancelled" || activity != "" || notes != "Notiz: frei" {
		t.Errorf("duplicate timer: %s %q %q", status, activity, notes)
	}
	if status, activity, notes, seconds := row(done); status != "completed" || activity != "Abbau" || notes != "Bühne links" || seconds != 900 {
		t.Errorf("completed entry: %s %q %q %d", status, activity, notes, seconds)
	}
	var logged int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM time_entry_events WHERE time_entry_id = $1 AND action = 'cancelled' AND old_values->>'status' = 'active'`, second).Scan(&logged); err != nil || logged != 1 {
		t.Errorf("log entries %d (%v)", logged, err)
	}
}
