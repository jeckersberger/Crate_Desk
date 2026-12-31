package postgres

import (
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sync"
	"testing"
)

func TestWarehouseCompetingCASAndReconciliationGuard(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	first := f.warehouse(t, rental.BlockStock, 2, nil)
	second := first
	second.OperationID = uuid.New()
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, c := range []rental.WarehouseCommand{first, second} {
		wg.Add(1)
		go func(c rental.WarehouseCommand) {
			defer wg.Done()
			_, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
			results <- err
		}(c)
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else {
			requireConflict(t, err)
		}
	}
	if accepted != 1 || f.stock(t).QuantityBlocked != 2 {
		t.Fatal("CAS accepted two physical bookings")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET quantity_total=99 WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{rental.ReceiveStock, rental.BlockStock} {
		c := f.warehouse(t, action, 1, nil)
		_, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
		requireConflict(t, err)
	}
}

func TestWarehousePreservesTransitAndOutstandingAndInactiveSource(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 10))
	transfer := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 3})
	f.mustTransfer(t, transfer.TransferID, f.transferCommand(t, transfer.TransferID, "dispatch"))
	f.must(t, f.command(rental.Allocate, 2))
	checkout := f.command(rental.Checkout, 2)
	checkout.LocationID = &a
	f.must(t, checkout)
	c := f.warehouse(t, rental.BlockStock, 2, &a)
	verify := func(_ context.Context, kind string, id uuid.UUID) error {
		if kind != "location_source" || id != a {
			return apperrors.ErrForbidden
		}
		return nil
	}
	result, err := f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, verify)
	if err != nil {
		t.Fatal(err)
	}
	if result.After.QuantityOutstanding != 2 || result.After.QuantityInTransit != 3 || result.After.QuantityTotal != 10 || result.After.QuantityAvailable != 3 || result.After.QuantityBlocked != 2 {
		t.Fatal("custody mutated", result.After)
	}
	incoming := f.warehouse(t, rental.ReceiveStock, 1, &a)
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, incoming, verify)
	if err == nil {
		t.Fatal("inactive destination accepted")
	}
	assertConserved(t, &result.After)
}
func TestWarehouseOperationNamespaceAndForeignFamilyFences(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	c := f.warehouse(t, rental.ReceiveStock, 1, nil)
	_, err := f.repo.ResolveWarehouse(ctx, f.tenant, f.actor, f.equipment, c.OperationID, rental.WarehouseResolve{Command: c})
	if err != nil {
		t.Fatal(err)
	}
	before := f.stock(t)
	stock := f.reconcile(t, 6, 6, 0)
	stock.OperationID = c.OperationID
	_, err = f.repo.ExecuteStock(ctx, f.tenant, f.actor, f.equipment, stock)
	requireConflict(t, err)
	allocation := f.command(rental.Allocate, 1)
	allocation.OperationID = c.OperationID
	_, err = f.execute(allocation)
	requireConflict(t, err)
	create := rental.FlightcaseCreate{OperationID: c.OperationID, Name: "Rejected reused operation", Items: []rental.FlightcaseExpected{}}
	_, err = f.repo.CreateFlightcase(ctx, f.tenant, f.actor, create)
	requireConflict(t, err)
	_, err = f.repo.ResolveFlightcaseOperation(ctx, f.tenant, f.actor, c.OperationID, caseResolve(nil, "create", create))
	requireConflict(t, err)
	count := rental.CountCreate{OperationID: c.OperationID, LocationIDs: []*uuid.UUID{nil}}
	_, err = f.repo.CreateCount(ctx, f.tenant, f.actor, count, allowLocation)
	requireConflict(t, err)
	sameResolution(t, before, f.stock(t))
	accepted := f.must(t, f.command(rental.Allocate, 1))
	c.OperationID = accepted.OperationID
	_, err = f.repo.ExecuteWarehouse(ctx, f.tenant, f.actor, f.equipment, c, allowLocation)
	requireConflict(t, err)
	_, err = f.repo.ResolveWarehouse(ctx, f.tenant, f.actor, f.equipment, c.OperationID, rental.WarehouseResolve{Command: c})
	requireConflict(t, err)
	// Existing older-family receipts still replay after installation of019.
	if _, err = f.pool.Exec(ctx, `INSERT INTO flightcase_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,'other','{}')`, f.tenant, uuid.New()); err != nil {
		t.Fatal("legacy flightcase trigger rejected unrelated UUID", err)
	}
	// Database guards protect old binaries as well as the early409 helper.
	if _, err = f.pool.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,'other','{}')`, f.tenant, stock.OperationID); err == nil {
		t.Fatal("old binary could commit cancelled UUID")
	}
}
