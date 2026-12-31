package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func TestEquipmentListSearchCombinesTextFiltersAndPages(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	repo := NewEquipmentRepo(f.pool)
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET name='100% Nebel',sku='FOG_1',barcode='BC-77' WHERE tenant_id=$1 AND id=$2`, f.tenant, f.equipment); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,sku,status,condition,quantity_total,quantity_available,is_active)
		SELECT gen_random_uuid(),$1,'Kabel '||n,'FOGX1-'||n,'retired','decommissioned',1,0,true FROM generate_series(1,120) n`, f.tenant); err != nil {
		t.Fatal(err)
	}
	available := "available"
	for _, c := range []struct {
		search string
		status *string
		tenant uuid.UUID
		page   int
		total  int64
		rows   int
	}{
		{"FOG_1", nil, f.tenant, 1, 1, 1},
		{"100%", nil, f.tenant, 1, 1, 1},
		{"bc-77", &available, f.tenant, 1, 1, 1},
		{"kabel", nil, f.tenant, 2, 120, 20},
		{"kabel", &available, f.tenant, 1, 0, 0},
		{"kabel", nil, uuid.New(), 1, 0, 0},
	} {
		search := c.search
		rows, total, err := repo.List(ctx, c.tenant, domain.EquipmentFilter{Search: &search, SearchSKU: true, Status: c.status, Page: c.page, PerPage: 100})
		if err != nil || total != c.total || len(rows) != c.rows {
			t.Fatalf("%+v: %d rows, total %d, %v", c, len(rows), total, err)
		}
	}
}
