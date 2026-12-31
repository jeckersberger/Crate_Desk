package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func (f *rentalFixture) warehouse(t *testing.T, action string, qty int64, location *uuid.UUID) rental.WarehouseCommand {
	t.Helper()
	s := f.stock(t)
	condition := "good"
	if action == rental.BlockStock {
		condition = "damaged"
	}
	return rental.WarehouseCommand{OperationID: uuid.New(), Action: action, ExpectedRevision: s.StockRevision, LocationID: location, Quantity: qty, Condition: condition, Reason: "Synthetische Lagerbuchung geprüft", Reference: "TEST-DELIVERY"}
}
func (f *rentalFixture) mustWarehouse(t *testing.T, c rental.WarehouseCommand) *rental.WarehouseReceipt {
	t.Helper()
	r, err := f.repo.ExecuteWarehouse(context.Background(), f.tenant, f.actor, f.equipment, c, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func TestWarehouseReceiveDamageReplayManifestAndHistory(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	location := uuid.New()
	c := f.warehouse(t, rental.ReceiveStock, 3, &location)
	receipt := f.mustWarehouse(t, c)
	if receipt.After.QuantityTotal != 8 || receipt.After.QuantityAvailable != 8 || receipt.After.Condition != receipt.Before.Condition || receipt.After.StockRevision != receipt.Before.StockRevision+1 || locationQuantity(receipt.After, &location, "available") != 3 {
		t.Fatal("incorrect inbound", receipt)
	}
	sum := sha256.Sum256([]byte(receipt.ManifestJSON))
	if hex.EncodeToString(sum[:]) != receipt.SHA256 {
		t.Fatal("invalid manifest")
	}
	damaged := f.warehouse(t, rental.BlockStock, 2, &location)
	blocked := f.mustWarehouse(t, damaged)
	if blocked.After.QuantityTotal != 8 || blocked.After.QuantityAvailable != 6 || blocked.After.QuantityBlocked != 2 || locationQuantity(blocked.After, &location, "available") != 1 || blocked.After.Condition != receipt.After.Condition {
		t.Fatal("incorrect damage")
	}
	denied := func(context.Context, string, uuid.UUID) error { return apperrors.ErrForbidden }
	retry, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, denied)
	if err != nil {
		t.Fatal(err)
	}
	sameResolution(t, receipt, retry)
	resolution, err := f.repo.ResolveWarehouse(ctx, f.tenant, f.actor, f.equipment, c.OperationID, rental.WarehouseResolve{Command: c})
	if err != nil || resolution.Outcome != "accepted" {
		t.Fatal(err)
	}
	sameResolution(t, receipt, resolution.Receipt)
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, uuid.New(), f.equipment, c, denied)
	requireConflict(t, err)
	altered := c
	altered.Reference = "changed"
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, altered, allowLocation)
	requireConflict(t, err)
	list, total, err := f.repo.WarehouseHistory(ctx, f.tenant, f.equipment, 1, 1)
	if err != nil || total != 2 || len(list) != 1 {
		t.Fatal(err, total)
	}
	sameResolution(t, blocked, &list[0])
	list, total, err = f.repo.WarehouseHistory(ctx, f.tenant, f.equipment, 2, 1)
	if err != nil || total != 2 || len(list) != 1 {
		t.Fatal(err, total)
	}
	sameResolution(t, receipt, &list[0])
	if _, _, err = f.repo.WarehouseHistory(ctx, uuid.New(), f.equipment, 1, 20); err == nil {
		t.Fatal("foreign history leaked")
	}
	stockHistory, err := f.repo.StockHistory(ctx, f.tenant, f.equipment)
	if err != nil || len(stockHistory) != 0 {
		t.Fatal("new actions leaked into old stock reader")
	}
	var opCount, outbox, history int
	if err = f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM rental_operations),(SELECT count(*) FROM rental_outbox),(SELECT count(*) FROM equipment_history WHERE action LIKE 'warehouse.%')`).Scan(&opCount, &outbox, &history); err != nil || opCount != 2 || outbox != 2 || history != 2 {
		t.Fatal(err, opCount, outbox, history)
	}
	for _, table := range []string{"warehouse_receipts", "warehouse_resolutions", "warehouse_operation_claims"} {
		if _, err = f.pool.Exec(ctx, "DELETE FROM "+table); err == nil {
			t.Fatal("immutable table deletable", table)
		}
	}
	if dir := os.Getenv("WAREHOUSE_WIRE_DIR"); dir != "" {
		raw, e := json.MarshalIndent(map[string]any{"command": c, "receipt": receipt, "damage_command": damaged, "damage_receipt": blocked, "resolution": resolution}, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		if e = os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "warehouse-wire.json"), raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestWarehouseFencingConcurrencyAndCAS(t *testing.T) {
	f := rentalTest(t, 20)
	ctx := context.Background()
	for i := 0; i < 8; i++ {
		c := f.warehouse(t, rental.ReceiveStock, 1, nil)
		var receipt *rental.WarehouseReceipt
		var resolution *rental.WarehouseResolution
		var executeErr, resolveErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			receipt, executeErr = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
		}()
		go func() {
			defer wg.Done()
			resolution, resolveErr = f.repo.ResolveWarehouse(ctx, f.tenant, f.actor, f.equipment, c.OperationID, rental.WarehouseResolve{Command: c})
		}()
		wg.Wait()
		if resolveErr != nil {
			t.Fatal(resolveErr)
		}
		if resolution.Outcome == "accepted" {
			if executeErr != nil || receipt == nil {
				t.Fatal(executeErr)
			}
			sameResolution(t, receipt, resolution.Receipt)
		} else {
			requireConflict(t, executeErr)
			_, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
			requireConflict(t, err)
		}
		retry, err := f.repo.ResolveWarehouse(ctx, f.tenant, f.actor, f.equipment, c.OperationID, rental.WarehouseResolve{Command: c})
		if err != nil {
			t.Fatal(err)
		}
		sameResolution(t, resolution, retry)
	}
	c := f.warehouse(t, rental.ReceiveStock, 1, nil)
	var wg sync.WaitGroup
	results := make(chan *rental.WarehouseReceipt, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
			if e != nil {
				t.Error(e)
				return
			}
			results <- r
		}()
	}
	wg.Wait()
	close(results)
	var first *rental.WarehouseReceipt
	for r := range results {
		if first == nil {
			first = r
		} else {
			sameResolution(t, first, r)
		}
	}
	stale := c
	stale.OperationID = uuid.New()
	_, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, stale, allowLocation)
	requireConflict(t, err)
}
func TestWarehouseGuardsAndAtomicRollback(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	c := f.warehouse(t, rental.ReceiveStock, 2147483647, nil)
	_, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
	requireConflict(t, err)
	c = f.warehouse(t, rental.BlockStock, 6, nil)
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
	requireConflict(t, err)
	foreign := uuid.New()
	c = f.warehouse(t, rental.ReceiveStock, 1, &foreign)
	before := f.stock(t)
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, func(context.Context, string, uuid.UUID) error { return apperrors.ErrNotFound })
	if err == nil {
		t.Fatal("foreign destination accepted")
	}
	sameResolution(t, before, f.stock(t))
	c.LocationID = nil
	if _, err = f.pool.Exec(ctx, `ALTER TABLE rental_outbox ADD CONSTRAINT reject_warehouse CHECK(event_type NOT LIKE 'warehouse.%') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
	if err == nil {
		t.Fatal("outbox failure accepted")
	}
	sameResolution(t, before, f.stock(t))
	var count int
	if err = f.pool.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM warehouse_receipts)+(SELECT COUNT(*) FROM warehouse_operation_claims)+(SELECT COUNT(*) FROM equipment_history WHERE action LIKE 'warehouse.%')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial commit", err, count)
	}
	if _, err = f.pool.Exec(ctx, `ALTER TABLE rental_outbox DROP CONSTRAINT reject_warehouse`); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"in_maintenance", "retired"} {
		if _, err = f.pool.Exec(ctx, `UPDATE equipment SET status=$2 WHERE id=$1`, f.equipment, status); err != nil {
			t.Fatal(err)
		}
		c = f.warehouse(t, rental.ReceiveStock, 1, nil)
		_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
		requireConflict(t, err)
		c.Condition = "damaged"
		r := f.mustWarehouse(t, c)
		if r.After.Status != status || r.After.Condition != r.Before.Condition {
			t.Fatal("global hold reactivated")
		}
	}
	if _, err = f.pool.Exec(ctx, `UPDATE equipment SET is_active=false WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	c = f.warehouse(t, rental.BlockStock, 1, nil)
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
	requireConflict(t, err)
}
func TestWarehouseDamagePreservesPreparedAndAllocationConflicts(t *testing.T) {
	f := rentalTest(t, 5)
	a := f.must(t, f.command(rental.Allocate, 4)).Allocation
	bind := f.packing(a.ID)
	f.mustPacking(t, bind)
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 4))
	before, _ := f.repo.ListPacking(context.Background(), f.tenant, &f.project, &bind.PacklistID)
	receipt := f.mustWarehouse(t, f.warehouse(t, rental.BlockStock, 3, nil))
	if receipt.After.PreparedRemaining != 4 || len(receipt.After.Conflicts) < 2 || receipt.After.QuantityTotal != 5 {
		t.Fatal("planning shortage hidden", receipt.After)
	}
	after, _ := f.repo.ListPacking(context.Background(), f.tenant, &f.project, &bind.PacklistID)
	sameResolution(t, before, after)
}
