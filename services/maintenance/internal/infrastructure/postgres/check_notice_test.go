package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
)

func TestDueChecksAreSummarizedPerCompanyAndDay(t *testing.T) {
	ctx, pool := context.Background(), migratedPool(t)
	company, quiet, soon := uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	echeck := func(tenant, device uuid.UUID, checked, next, result string) {
		t.Helper()
		exec(`INSERT INTO echeck_records (id, tenant_id, equipment_id, check_date, next_check_date, result) VALUES ($1,$2,$3,$4::date,$5::date,$6)`,
			uuid.New(), tenant, device, checked, next, result)
	}
	plan := func(tenant uuid.UUID, due string, active bool) {
		t.Helper()
		exec(`INSERT INTO maintenance_schedules (tenant_id, equipment_id, name, next_due_at, is_active) VALUES ($1,$2,'Motor',$3::date,$4)`, tenant, uuid.New(), due, active)
	}
	overdue, renewed := uuid.New(), uuid.New()
	echeck(company, overdue, "2025-01-10", "2026-01-10", "passed")
	echeck(company, overdue, "2026-04-20", "2027-04-20", "pending") // unvollständig, zählt nicht
	echeck(company, renewed, "2024-01-10", "2025-01-10", "passed")
	echeck(company, renewed, "2026-04-01", "2027-04-01", "passed")
	echeck(company, uuid.New(), "2025-05-10", "2026-05-10", "passed")
	plan(company, "2026-04-30", true)
	plan(company, "2026-04-01", false)
	plan(quiet, "2026-08-01", true)
	plan(soon, "2026-05-14", true)

	run := func(day string) map[uuid.UUID]notify.Message {
		t.Helper()
		messages, err := application.CheckNotices(NewCheckNoticeRepo(pool))(ctx, day)
		if err != nil {
			t.Fatal(err)
		}
		found := map[uuid.UUID]notify.Message{}
		for _, m := range messages {
			if _, twice := found[m.TenantID]; twice || m.UserID != nil || m.Type != "checks_due" {
				t.Fatalf("unerwartet: %+v", m)
			}
			found[m.TenantID] = m
		}
		return found
	}
	first := run("2026-04-30")
	if m := first[company]; len(first) != 2 || m.Title != "2 Prüfungen sind fällig" ||
		m.Text != "1 E-Check und 1 Wartungsplan heute fällig oder überfällig. In den nächsten 14 Tagen: 1 Prüfung." {
		t.Fatalf("Hinweise: %+v", first)
	}
	if first[soon].Title != "Prüfungen stehen bald an" {
		t.Fatalf("Vorlauf: %+v", first[soon])
	}
	next := run("2026-05-01")
	if _, again := next[soon]; again || len(next) != 1 {
		t.Fatalf("auf den Vorlauf wird nur einmal hingewiesen: %+v", next)
	}
	if run("2026-04-30")[company].ID != first[company].ID || next[company].ID == first[company].ID {
		t.Fatal("die Kennung gilt je Firma und Tag")
	}
}
