package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func seedLargeCountCatalog(t *testing.T, f *rentalFixture) {
	t.Helper()
	_, err := f.pool.Exec(context.Background(), `INSERT INTO equipment(id,tenant_id,name,barcode,status,condition,quantity_total,quantity_available,is_active,created_at) SELECT gen_random_uuid(),$1,'Catalog filler '||n,'FILLER-'||n,'available','operational',2,2,true,'2026-01-01T00:00:00Z' FROM generate_series(1,501) n`, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
}
func TestCountExplicitSubsetAboveFiveHundredAndWireProof(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	seedLargeCountCatalog(t, f)
	second := addCountEquipment(t, f, 3)
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET is_active=false WHERE id=$1`, second); err != nil {
		t.Fatal(err)
	}
	_, err := f.repo.CreateCount(ctx, f.tenant, f.actor, rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil}}, allowLocation)
	if err == nil {
		t.Fatal("unbounded all-equipment count accepted above500")
	}
	c := rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil}, EquipmentIDs: []uuid.UUID{second, f.equipment}, Notes: "Teilbestand – synthetische Testdaten"}
	accepted, err := f.repo.CreateCount(ctx, f.tenant, f.actor, c, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Check.ScopeMode != "subset" || accepted.Check.EquipmentCount != 2 || accepted.Check.LineCount != 2 || len(accepted.Lines) != 0 {
		t.Fatal("wrong subset receipt", accepted)
	}
	detail := f.countDetail(t, accepted.CountID)
	selected := map[uuid.UUID]bool{f.equipment: true, second: true}
	if len(detail.Equipment) != 2 || len(detail.Lines) != 2 {
		t.Fatal("scope not exact")
	}
	for _, e := range detail.Equipment {
		if !selected[e.EquipmentID] {
			t.Fatal("unselected equipment frozen")
		}
	}
	for _, line := range detail.Lines {
		if !selected[line.EquipmentID] || line.LocationID != nil || line.ExpectedBlocked != 0 || line.ExpectedAvailable != map[uuid.UUID]int64{f.equipment: 5, second: 3}[line.EquipmentID] {
			t.Fatal("wrong frozen baseline", line)
		}
	}
	denied := func(context.Context, string, uuid.UUID) error { return apperrors.ErrForbidden }
	replay, err := f.repo.CreateCount(ctx, f.tenant, f.actor, c, denied)
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, accepted, replay)
	resolution, err := f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, resolutionRequest(nil, c))
	if err != nil || resolution.Outcome != "accepted" {
		t.Fatal(err)
	}
	sameResolution(t, accepted, resolution.Receipt)
	changed := c
	changed.EquipmentIDs = []uuid.UUID{f.equipment, uuid.New()}
	_, err = f.repo.CreateCount(ctx, f.tenant, f.actor, changed, allowLocation)
	requireConflict(t, err)
	_, err = f.repo.ResolveCount(ctx, f.tenant, f.actor, c.OperationID, resolutionRequest(nil, changed))
	requireConflict(t, err)
	if directory := os.Getenv("COUNT_SUBSET_WIRE_DIR"); directory != "" {
		raw, err := json.MarshalIndent(map[string]any{"tenant_id": f.tenant, "actor_id": f.actor, "create_command": c, "create_receipt": accepted, "detail": detail, "accepted_resolution": resolution}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(directory, "count-subset-wire.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.measureCount(t, accepted.CountID, f.equipment, nil, 4, 0)
	f.measureCount(t, accepted.CountID, second, nil, 2, 0)
	completed := f.mustCount(t, accepted.CountID, f.countCommand(t, accepted.CountID, "complete"))
	if len(completed.Changes) != 2 {
		t.Fatal("completion escaped subset")
	}
	var changedExcluded int
	err = f.pool.QueryRow(ctx, `SELECT count(*) FROM equipment WHERE tenant_id=$1 AND id<>ALL($2::uuid[]) AND (quantity_total<>2 OR quantity_available<>2 OR stock_revision<>0)`, f.tenant, c.EquipmentIDs).Scan(&changedExcluded)
	if err != nil || changedExcluded != 0 {
		t.Fatal("excluded stock changed", changedExcluded, err)
	}
	foreignTenant, foreignID := uuid.New(), uuid.New()
	_, err = f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'Foreign','available','operational',1,1,true)`, foreignID, foreignTenant)
	if err != nil {
		t.Fatal(err)
	}
	c.OperationID = uuid.New()
	c.EquipmentIDs = []uuid.UUID{f.equipment, foreignID}
	_, err = f.repo.CreateCount(ctx, f.tenant, f.actor, c, allowLocation)
	if err == nil {
		t.Fatal("foreign equipment accepted")
	}
	var partial int
	err = f.pool.QueryRow(ctx, `SELECT count(*) FROM stock_counts WHERE tenant_id=$1 AND id=$2`, f.tenant, uuid.NewSHA1(f.tenant, []byte("stock-count:"+c.OperationID.String()))).Scan(&partial)
	if err != nil || partial != 0 {
		t.Fatal("foreign selection wrote partial count")
	}
}
func TestEquipmentSubsetCatalogPaginationAndSearch(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	seedLargeCountCatalog(t, f)
	repo := NewEquipmentRepo(f.pool)
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET name='Special Beam',description='Copper housing',barcode='BAR-SELECT',serial_number='SER-SELECT',sku='SKU-NOT-SEARCHABLE',is_active=false WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	seen := map[uuid.UUID]bool{}
	var previous string
	for page := 1; page <= 6; page++ {
		rows, total, err := repo.List(ctx, f.tenant, domain.EquipmentFilter{Page: page, PerPage: 100})
		if err != nil || total != 502 {
			t.Fatal(total, err)
		}
		for _, e := range rows {
			if seen[e.ID] {
				t.Fatal("duplicate between catalog pages", e.ID)
			}
			seen[e.ID] = true
			if e.ID != f.equipment {
				if previous != "" && previous < e.ID.String() {
					t.Fatal("unstable imported timestamp tie order")
				}
				previous = e.ID.String()
			}
		}
	}
	if len(seen) != 502 {
		t.Fatal("catalog omitted equipment")
	}
	for _, term := range []string{"beam", "copper", "bar-select", "ser-select"} {
		rows, total, err := repo.List(ctx, f.tenant, domain.EquipmentFilter{Page: 1, PerPage: 100, Search: &term})
		if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != f.equipment || rows[0].IsActive {
			t.Fatal("selection search/inactive contract", term, total, err)
		}
	}
	for _, term := range []string{"SKU-NOT-SEARCHABLE", "absent"} {
		rows, total, err := repo.List(ctx, f.tenant, domain.EquipmentFilter{Page: 1, PerPage: 100, Search: &term})
		if err != nil || total != 0 || len(rows) != 0 {
			t.Fatal("unexpected search fields", term, total, err)
		}
	}
	rows, total, err := repo.List(ctx, uuid.New(), domain.EquipmentFilter{Page: 1, PerPage: 100})
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatal("tenant catalog leaked")
	}
	rows, total, err = repo.Search(ctx, f.tenant, "copper", 1, 100)
	if err != nil || total != 1 || len(rows) != 1 {
		t.Fatal("full text search contract", err)
	}
}
