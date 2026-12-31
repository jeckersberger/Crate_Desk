package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestRepairCostsCountFinishedRepairsOnly(t *testing.T) {
	ctx, pool := context.Background(), migratedPool(t)
	tenant, device := uuid.New(), uuid.New()
	add := func(tenant uuid.UUID, kind, status string, cost int64, completed any) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO maintenance_tasks(tenant_id,equipment_id,title,task_type,status,cost,completed_at) VALUES($1,$2,'x',$3,$4,$5,$6::timestamptz)`,
			tenant, device, kind, status, cost, completed); err != nil {
			t.Fatal(err)
		}
	}
	add(tenant, "repair", "completed", 5000, "2026-03-10T12:00:00Z")
	add(tenant, "repair", "completed", 2500, "2026-03-31T21:30:00Z") // 23:30 Uhr in Berlin
	add(tenant, "repair", "completed", 9900, "2026-03-31T22:30:00Z") // schon April
	add(tenant, "maintenance", "completed", 800, "2026-03-10T12:00:00Z")
	add(tenant, "repair", "pending", 700, nil)
	add(uuid.New(), "repair", "completed", 600, "2026-03-10T12:00:00Z")
	costs, err := NewTaskRepo(pool).RepairCosts(ctx, tenant, "2026-03-01", "2026-03-31")
	if err != nil || len(costs) != 1 || costs[0].EquipmentID != device || costs[0].Repairs != 2 || costs[0].Cost != 7500 {
		t.Fatalf("Kosten: %+v %v", costs, err)
	}
}
