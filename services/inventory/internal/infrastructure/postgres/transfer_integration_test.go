package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"testing"
)

func (f *rentalFixture) createTransfer(t *testing.T, lines ...rental.TransferPlanLine) *rental.TransferResult {
	t.Helper()
	result, err := f.repo.CreateTransfer(context.Background(), f.tenant, f.actor, rental.TransferCreate{OperationID: uuid.New(), Items: lines}, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func (f *rentalFixture) transferCommand(t *testing.T, id uuid.UUID, action string, items ...rental.TransferReceiptLine) rental.TransferCommand {
	t.Helper()
	detail, err := f.repo.TransferDetail(context.Background(), f.tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	c := rental.TransferCommand{OperationID: uuid.New(), Action: action, ExpectedRevision: &detail.Transfer.Revision, Reason: "Physical quantities verified", Items: items}
	affected := map[uuid.UUID]bool{}
	for _, l := range detail.Lines {
		for _, item := range items {
			if item.LineID == l.ID {
				affected[l.EquipmentID] = true
			}
		}
	}
	if action != "cancel" {
		for _, e := range detail.Equipment {
			if affected[e.EquipmentID] || action == "dispatch" {
				c.ExpectedStockRevisions = append(c.ExpectedStockRevisions, rental.TransferStockRevision{EquipmentID: e.EquipmentID, ExpectedRevision: e.Stock.StockRevision})
			}
		}
	}
	return c
}
func (f *rentalFixture) mustTransfer(t *testing.T, id uuid.UUID, c rental.TransferCommand) *rental.TransferResult {
	t.Helper()
	r, err := f.repo.ExecuteTransfer(context.Background(), f.tenant, f.actor, id, c, allowLocation)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func transferReceipt(id uuid.UUID, a, b int64) rental.TransferReceiptLine {
	return rental.TransferReceiptLine{LineID: id, QuantityAvailable: &a, QuantityBlocked: &b}
}
func TestTransferLifecycleTransitCustodyReplayHistory(t *testing.T) {
	f := rentalTest(t, 10)
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 10))
	created := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 7})
	if f.stock(t).QuantityAvailable != 10 {
		t.Fatal("planning changed stock")
	}
	command := f.transferCommand(t, created.TransferID, "dispatch")
	dispatched := f.mustTransfer(t, created.TransferID, command)
	s := f.stock(t)
	assertConserved(t, s)
	if s.QuantityInTransit != 7 || s.QuantityAvailable != 3 || s.QuantityOutstanding != 0 || locationQuantity(*s, &a, "available") != 3 || len(dispatched.Changes) != 1 {
		t.Fatal("dispatch did not establish distinct custody")
	}
	replay, err := f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, created.TransferID, command, func(context.Context, string, uuid.UUID) error {
		t.Error("replay called references")
		return apperrors.ErrInternal
	})
	if err != nil {
		t.Fatal(err)
	}
	one, _ := json.Marshal(dispatched)
	two, _ := json.Marshal(replay)
	if string(one) != string(two) {
		t.Fatal("replayed receipt changed")
	}
	_, err = f.repo.ExecuteTransfer(ctx, f.tenant, uuid.New(), created.TransferID, command, allowLocation)
	requireConflict(t, err)
	command.Reason = "changed"
	_, err = f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, created.TransferID, command, allowLocation)
	requireConflict(t, err)
	_, err = f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, created.TransferID, f.transferCommand(t, created.TransferID, "cancel"), allowLocation)
	requireConflict(t, err)
	f.mustTransfer(t, created.TransferID, f.transferCommand(t, created.TransferID, "receive", transferReceipt(created.Lines[0].ID, 2, 1)))
	s = f.stock(t)
	if s.QuantityInTransit != 4 || s.QuantityAvailable != 5 || s.QuantityBlocked != 1 {
		t.Fatal("partial damaged receipt wrong")
	}
	assertConserved(t, s)
	_, err = f.repo.ExecuteTransfer(ctx, f.tenant, f.actor, created.TransferID, f.transferCommand(t, created.TransferID, "receive", transferReceipt(created.Lines[0].ID, 5, 0)), allowLocation)
	requireConflict(t, err)
	f.mustTransfer(t, created.TransferID, f.transferCommand(t, created.TransferID, "return_to_source", transferReceipt(created.Lines[0].ID, 1, 1)))
	loss := rental.TransferReceiptLine{LineID: created.Lines[0].ID, Quantity: countNumber(2)}
	finished := f.mustTransfer(t, created.TransferID, f.transferCommand(t, created.TransferID, "resolve_loss", loss))
	s = f.stock(t)
	assertConserved(t, s)
	if finished.Transfer.Status != "completed" || s.QuantityInTransit != 0 || s.QuantityTotal != 8 || s.QuantityAvailable != 6 || s.QuantityBlocked != 2 || finished.Lines[0].QuantityLost != 2 {
		t.Fatal("terminal accounting wrong")
	}
	history, total, err := f.repo.TransferHistory(ctx, f.tenant, created.TransferID, 1, 2)
	if err != nil || total != 5 || len(history) != 2 || history[0].Action != "resolve_loss" {
		t.Fatalf("history pagination: %v %d %+v", err, total, history)
	}
	stockHistory, err := f.repo.StockHistory(ctx, f.tenant, f.equipment)
	if err != nil || len(stockHistory) != 4 {
		t.Fatalf("stock transfer history missing/duplicated: %v %d", err, len(stockHistory))
	}
}
func TestTransferPreservesRentalCountReconcileAndPreparation(t *testing.T) {
	f := rentalTest(t, 10)
	a, b := uuid.New(), uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 10))
	allocation := f.must(t, f.command(rental.Allocate, 8)).Allocation
	checkout := f.command(rental.Checkout, 2)
	checkout.LocationID = &a
	f.must(t, checkout)
	created := f.createTransfer(t, rental.TransferPlanLine{EquipmentID: f.equipment, FromLocationID: a, ToLocationID: b, StockClass: "available", Quantity: 4})
	bind := f.packing(allocation.ID)
	f.mustPacking(t, bind)
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 8))
	_, err := f.repo.ExecuteTransfer(context.Background(), f.tenant, f.actor, created.TransferID, f.transferCommand(t, created.TransferID, "dispatch"), allowLocation)
	requireConflict(t, err)
	f.mustPacking(t, packingNext(packingNext(bind, rental.SetPacked, 8), rental.SetPacked, 2))
	f.mustTransfer(t, created.TransferID, f.transferCommand(t, created.TransferID, "dispatch"))
	s := f.stock(t)
	if s.QuantityOutstanding != 2 || s.QuantityInTransit != 4 || len(s.Conflicts) == 0 {
		t.Fatal("planning/custody was rewritten")
	}
	_, err = f.execute(f.command(rental.Allocate, 7))
	requireConflict(t, err)
	bad := f.reconcile(t, 6, 4, 0)
	_, err = f.stockCommand(bad)
	requireConflict(t, err)
	if _, err = f.stockCommand(f.reconcile(t, 10, 4, 0)); err != nil {
		t.Fatal(err)
	}
	count := f.createCount(t, []uuid.UUID{f.equipment}, &a)
	f.measureCount(t, count.CountID, f.equipment, &a, 3, 0)
	f.mustCount(t, count.CountID, f.countCommand(t, count.CountID, "complete"))
	s = f.stock(t)
	if s.QuantityInTransit != 4 || s.QuantityOutstanding != 2 || s.QuantityTotal != 9 {
		t.Fatal("count swallowed custody")
	}
	assertConserved(t, s)
	checkin := f.command(rental.Checkin, 1)
	checkin.Disposition = rental.Serviceable
	checkin.LocationID = &b
	f.must(t, checkin)
	s = f.stock(t)
	if s.QuantityInTransit != 4 || s.QuantityOutstanding != 1 || s.QuantityTotal != 9 {
		t.Fatal("rental changed transit")
	}
	assertConserved(t, s)
	repo := NewEquipmentRepo(f.pool)
	if err := repo.Deactivate(context.Background(), f.equipment, f.tenant); err == nil {
		t.Fatal("deleted equipment with transit")
	}
}
