package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func TestLowStockIsAnnouncedOncePerUndershoot(t *testing.T) {
	f := stockListTest(t)
	ctx := context.Background()
	outbox := NewLowStockRepo(f.pool)
	tape := f.add(t, f.tenant, "Band", domain.KindConsumable, 12, 12, 10, map[uuid.UUID]int{f.yard: 12})
	if err := f.repo.SetWarehouseMinimum(ctx, f.tenant, tape, f.north, 5); err != nil {
		t.Fatal(err)
	}
	foreign := uuid.New()
	f.add(t, foreign, "Fremd", domain.KindDevice, 1, 1, 2, nil)

	set := func(quantity int) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE equipment SET quantity_total=$2,quantity_available=$2 WHERE id=$1`, tape, quantity); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `UPDATE equipment_location_stock SET quantity_available=$2 WHERE equipment_id=$1`, tape, quantity); err != nil {
			t.Fatal(err)
		}
	}
	// pass runs one round and returns what waits for our company.
	pass := func(mark bool) []domain.LowStockAlert {
		t.Helper()
		if err := outbox.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		var mine []domain.LowStockAlert
		for range 5 {
			alerts, err := outbox.Claim(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range alerts {
				if a.TenantID != alerts[0].TenantID {
					t.Fatal("companies were mixed")
				}
				if a.TenantID != f.tenant {
					continue
				}
				mine = append(mine, a)
				if mark {
					if err := outbox.MarkNotified(ctx, []uuid.UUID{a.ID}); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		return mine
	}
	if got := pass(true); len(got) != 0 {
		t.Fatalf("enough stock: %+v", got)
	}
	set(8)
	got := pass(false)
	if len(got) != 1 || got[0].Name != "Band" || got[0].Quantity != 8 || got[0].MinimumStock != 10 || got[0].Unit != domain.DefaultUnit || got[0].WarehouseID != nil {
		t.Fatalf("%+v", got)
	}
	first := got[0].ID
	if got := pass(false); len(got) != 0 {
		t.Fatal("a failed message must wait before it is repeated")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE low_stock_alerts SET next_attempt_at=NOW()`); err != nil {
		t.Fatal(err)
	}
	if got := pass(true); len(got) != 1 || got[0].ID != first {
		t.Fatalf("repeated with another id: %+v", got)
	}
	set(7)
	if got := pass(true); len(got) != 0 {
		t.Fatalf("announced twice: %+v", got)
	}
	set(3)
	if got := pass(true); len(got) != 1 || got[0].WarehouseID == nil || got[0].WarehouseName != "Außenlager Nord" || got[0].MinimumStock != 5 {
		t.Fatalf("minimum of the warehouse: %+v", got)
	}
	set(20)
	if got := pass(true); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	set(1)
	if got := pass(true); len(got) != 2 {
		t.Fatalf("after recovery it must be announced again: %+v", got)
	}
}
