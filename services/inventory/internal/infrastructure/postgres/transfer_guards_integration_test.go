package postgres

import (
	"context"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"sync"
	"testing"
	"time"
)

func TestTransferConcurrentDispatchAndRollback(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 5))
	plan := rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 4}
	orders := []*rental.TransferResult{f.createTransfer(t, plan), f.createTransfer(t, plan)}
	commands := []rental.TransferCommand{f.transferCommand(t, orders[0].TransferID, "dispatch"), f.transferCommand(t, orders[1].TransferID, "dispatch")}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := range orders {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, orders[i].TransferID, commands[i], allowLocation)
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else {
			requireConflict(t, err)
		}
	}
	if success != 1 || f.stock(t).QuantityInTransit != 4 {
		t.Fatal("concurrent orders double-dispatched source")
	}
	var outbox int
	if err := f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM rental_outbox WHERE event_type='stock.transfer_dispatched'`).Scan(&outbox); err != nil || outbox != 1 {
		t.Fatal("duplicate dispatch event")
	}
	// A late outbox failure must roll back line custody, physical stock, history,
	// operation receipt and order revision together.
	next := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 1})
	cmd := f.transferCommand(t, next.TransferID, "dispatch")
	before := f.stock(t)
	if _, err := f.pool.Exec(ctx, `CREATE FUNCTION reject_transfer_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.event_type='stock.transfer_dispatched' THEN RAISE EXCEPTION 'test rollback'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_transfer_outbox BEFORE INSERT ON rental_outbox FOR EACH ROW EXECUTE FUNCTION reject_transfer_outbox()`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, next.TransferID, cmd, allowLocation); err == nil {
		t.Fatal("outbox failure accepted")
	}
	after := f.stock(t)
	if after.StockRevision != before.StockRevision || after.QuantityInTransit != before.QuantityInTransit {
		t.Fatal("failed transaction leaked stock")
	}
	detail, err := f.repo.TransferDetail(ctx, f.tenant, next.TransferID)
	if err != nil || detail.Transfer.Revision != 1 || detail.Lines[0].QuantityInTransit != 0 {
		t.Fatal("failed transaction leaked custody")
	}
	var saved int
	if err = f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM rental_operations WHERE operation_id=$1`, cmd.OperationID).Scan(&saved); err != nil || saved != 0 {
		t.Fatal("failed receipt persisted")
	}
	if _, err = f.pool.Exec(ctx, `DROP TRIGGER reject_transfer_outbox ON rental_outbox`); err != nil {
		t.Fatal(err)
	}
	f.mustTransfer(t, next.TransferID, cmd)
}
func TestTransferLegacyZeroRevisionTenantInactiveBlockedAndAvailability(t *testing.T) {
	f := rentalTest(t, 3)
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	// Location migration/legacy imports can have a valid located balance at rev0.
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment_location_stock(tenant_id,equipment_id,location_id,quantity_available) VALUES($1,$2,$3,3)`, f.tenant, f.equipment, a); err != nil {
		t.Fatal(err)
	}
	plan := rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 3}
	_, err := f.repo.CreateTransfer(ctx, f.tenant, f.actor, rental.TransferCreate{OperationID: uuid.New(), Items: []rental.TransferPlanLine{plan}}, func(context.Context, string, uuid.UUID) error { return apperrors.ErrForbidden })
	if err == nil {
		t.Fatal("foreign location accepted")
	}
	order := f.createTransfer(t, plan)
	cmd := f.transferCommand(t, order.TransferID, "dispatch")
	if cmd.ExpectedStockRevisions[0].ExpectedRevision != 0 {
		t.Fatal("fixture revision not zero")
	}
	inactiveSource := func(_ context.Context, kind string, id uuid.UUID) error {
		if id == a && kind != "location_source" {
			return conflict("inactive")
		}
		return nil
	}
	if _, err = f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, order.TransferID, cmd, inactiveSource); err != nil {
		t.Fatal(err)
	}
	s := f.stock(t)
	if s.Status != "in_transit" || s.ReconciliationRequired {
		t.Fatal("all-transit stock status invalid")
	}
	summaries, err := NewAvailabilityRepo(f.pool).GetTypeAvailability(ctx, f.tenant, domain.AvailabilityFilter{From: time.Now().UTC(), To: time.Now().UTC().Add(time.Hour)})
	if err != nil || len(summaries) != 1 || summaries[0].Available != 0 || summaries[0].InTransit != 3 || summaries[0].TotalQuantity != 3 {
		t.Fatalf("transit advertised as available: %+v %v", summaries, err)
	}
	_, err = f.repo.TransferDetail(ctx, uuid.New(), order.TransferID)
	if err == nil {
		t.Fatal("foreign tenant order readable")
	}
	ret := f.transferCommand(t, order.TransferID, "return_to_source", transferReceipt(order.Lines[0].ID, 1, 0))
	_, err = f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, order.TransferID, ret, inactiveSource)
	requireConflict(t, err)
	f.mustTransfer(t, order.TransferID, f.transferCommand(t, order.TransferID, "receive", transferReceipt(order.Lines[0].ID, 0, 3)))
	blocked := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: b, ToLocationID: a, StockClass: "blocked", Quantity: 3})
	f.mustTransfer(t, blocked.TransferID, f.transferCommand(t, blocked.TransferID, "dispatch"))
	_, err = f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, blocked.TransferID, f.transferCommand(t, blocked.TransferID, "receive", transferReceipt(blocked.Lines[0].ID, 1, 0)), allowLocation)
	requireConflict(t, err)
	f.mustTransfer(t, blocked.TransferID, f.transferCommand(t, blocked.TransferID, "return_to_source", transferReceipt(blocked.Lines[0].ID, 0, 3)))
	s = f.stock(t)
	assertConserved(t, s)
	if s.QuantityBlocked != 3 || s.QuantityInTransit != 0 {
		t.Fatal("blocked return changed class")
	}
}
func TestTransferMultiEquipmentBatchAndAggregateSources(t *testing.T) {
	f := rentalTest(t, 5)
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 5))
	other := addCountEquipment(t, f, 2)
	order := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 3}, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: c, StockClass: "available", Quantity: 3}, rental.TransferPlanLine{EquipmentID: other, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 1})
	_, err := f.repo.ExecuteTransfer(context.Background(), f.tenant, f.actor, order.TransferID, f.transferCommand(t, order.TransferID, "dispatch"), allowLocation)
	requireConflict(t, err)
	if f.stock(t).QuantityAvailable != 5 || f.stock(t).QuantityInTransit != 0 {
		t.Fatal("batch partially applied")
	}
	cancelled := f.mustTransfer(t, order.TransferID, f.transferCommand(t, order.TransferID, "cancel"))
	if cancelled.Transfer.Status != "cancelled" || len(cancelled.Changes) != 0 {
		t.Fatal("cancel moved stock")
	}
	if _, err = f.pool.Exec(context.Background(), `INSERT INTO equipment_location_stock(tenant_id,equipment_id,location_id,quantity_available) VALUES($1,$2,$3,2)`, f.tenant, other, a); err != nil {
		t.Fatal(err)
	}
	order = f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 2}, rental.TransferPlanLine{EquipmentID: other, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 2})
	count := f.createCount(t, []uuid.UUID{f.equipment, other}, &a)
	f.measureCount(t, count.CountID, f.equipment, &a, 5, 0)
	f.measureCount(t, count.CountID, other, &a, 2, 0)
	dispatched := f.mustTransfer(t, order.TransferID, f.transferCommand(t, order.TransferID, "dispatch"))
	if len(dispatched.Changes) != 2 {
		t.Fatal("multi-equipment dispatch missing proof")
	}
	_, err = f.repo.ExecuteCount(context.Background(), f.tenant, f.actor, count.CountID, f.countCommand(t, count.CountID, "complete"), allowLocation)
	requireConflict(t, err)
	items := []rental.TransferReceiptLine{}
	for _, line := range order.Lines {
		items = append(items, transferReceipt(line.ID, 2, 0))
	}
	command := f.transferCommand(t, order.TransferID, "receive", items...)
	var wg sync.WaitGroup
	acks := make(chan *rental.TransferResult, 3)
	errors := make(chan error, 3)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ack, err := f.repo.ExecuteTransfer(context.Background(), f.tenant, f.actor, order.TransferID, command, allowLocation)
			acks <- ack
			errors <- err
		}()
	}
	wg.Wait()
	close(acks)
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	for ack := range acks {
		if ack.Transfer.Status != "completed" || len(ack.Changes) != 2 {
			t.Fatal("multi-equipment receive not atomic")
		}
	}
	for _, id := range []uuid.UUID{f.equipment, other} {
		stock, err := f.repo.Stock(context.Background(), f.tenant, id)
		if err != nil {
			t.Fatal(err)
		}
		assertConserved(t, stock)
		if stock.QuantityInTransit != 0 || locationQuantity(*stock, &b, "available") != 2 {
			t.Fatal("retry duplicated receipts")
		}
	}
}
