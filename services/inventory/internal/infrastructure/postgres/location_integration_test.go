package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sync"
	"testing"
)

func (f *rentalFixture) moveCommand(t *testing.T, from, to *uuid.UUID, class string, quantity int) rental.LocationCommand {
	t.Helper()
	s := f.stock(t)
	return rental.LocationCommand{OperationID: uuid.New(), Action: rental.MoveStock, ExpectedRevision: &s.StockRevision, FromLocationID: from, ToLocationID: to, StockClass: class, Quantity: quantity, Reason: "Confirmed physical movement"}
}
func allowLocation(context.Context, string, uuid.UUID) error { return nil }
func (f *rentalFixture) move(c rental.LocationCommand) (*rental.LocationResult, error) {
	return f.repo.ExecuteLocation(context.Background(), f.tenant, f.actor, f.equipment, c, allowLocation)
}
func (f *rentalFixture) mustMove(t *testing.T, c rental.LocationCommand) *rental.LocationResult {
	t.Helper()
	r, err := f.move(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func assertConserved(t *testing.T, s *rental.StockSnapshot) {
	t.Helper()
	available, blocked := s.UnassignedAvailable, s.UnassignedBlocked
	if available < 0 || blocked < 0 {
		t.Fatal("negative residual")
	}
	for _, b := range s.Locations {
		available += b.QuantityAvailable
		blocked += b.QuantityBlocked
		if b.QuantityAvailable < 0 || b.QuantityBlocked < 0 {
			t.Fatal("negative location")
		}
	}
	if available != s.QuantityAvailable || blocked != s.QuantityBlocked || available+blocked+s.QuantityOutstanding+s.QuantityInTransit != s.QuantityTotal {
		t.Fatalf("stock not conserved: %+v", s)
	}
}

func TestLocationSplitConservationReplayAndTenant(t *testing.T) {
	f := rentalTest(t, 10)
	a, b := uuid.New(), uuid.New()
	// Legacy metadata never assigns real stock.
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET location_id=$2 WHERE id=$1`, f.equipment, a); err != nil {
		t.Fatal(err)
	}
	initial := f.stock(t)
	if len(initial.Locations) != 0 || initial.UnassignedAvailable != 10 {
		t.Fatal("legacy metadata assigned physical stock")
	}
	first := f.moveCommand(t, nil, &a, "available", 6)
	accepted := f.mustMove(t, first)
	if accepted.After.StockRevision != accepted.Before.StockRevision+1 || accepted.After.QuantityAvailable != 10 || accepted.After.UnassignedAvailable != 4 {
		t.Fatal("invalid move receipt")
	}
	f.mustMove(t, f.moveCommand(t, &a, &b, "available", 2))
	s := f.stock(t)
	if locationQuantity(*s, &a, "available") != 4 || locationQuantity(*s, &b, "available") != 2 {
		t.Fatal("split lost")
	}
	assertConserved(t, s)
	replay, err := f.repo.ExecuteLocation(context.Background(), f.tenant, f.actor, f.equipment, first, func(context.Context, string, uuid.UUID) error {
		t.Error("replay verified reference")
		return apperrors.ErrInternal
	})
	if err != nil {
		t.Fatal(err)
	}
	one, _ := json.Marshal(accepted)
	two, _ := json.Marshal(replay)
	if string(one) != string(two) {
		t.Fatal("receipt changed")
	}
	_, err = f.repo.ExecuteLocation(context.Background(), f.tenant, uuid.New(), f.equipment, first, allowLocation)
	requireConflict(t, err)
	changed := first
	changed.Reason = "Changed"
	_, err = f.move(changed)
	requireConflict(t, err)
	_, err = f.repo.ExecuteLocation(context.Background(), f.tenant, f.actor, uuid.New(), first, allowLocation)
	requireConflict(t, err)
	_, err = f.repo.ExecuteLocation(context.Background(), uuid.New(), f.actor, f.equipment, f.moveCommand(t, nil, &a, "available", 1), allowLocation)
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("foreign equipment exposed")
	}
	_, err = f.repo.LocationHistory(context.Background(), uuid.New(), f.equipment, 100)
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("foreign history exposed")
	}
	history, err := f.repo.LocationHistory(context.Background(), f.tenant, f.equipment, 100)
	if err != nil || len(history) != 2 {
		t.Fatalf("history missing: %v", err)
	}
	_, err = f.move(f.moveCommand(t, &a, nil, "available", 5))
	requireConflict(t, err)
	denied := f.moveCommand(t, nil, &b, "available", 1)
	_, err = f.repo.ExecuteLocation(context.Background(), f.tenant, f.actor, f.equipment, denied, func(context.Context, string, uuid.UUID) error { return apperrors.ErrNotFound })
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("foreign reference accepted")
	}
}

func TestLocationRentalSourcesReturnsRepairAndReconcile(t *testing.T) {
	f := rentalTest(t, 8)
	a, b := uuid.New(), uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 5))
	f.must(t, f.command(rental.Allocate, 8))
	_, err := f.execute(f.command(rental.Checkout, 1))
	requireConflict(t, err)
	out := f.command(rental.Checkout, 2)
	out.SourceUnassigned = true
	ack := f.must(t, out)
	if ack.FromLocationID != nil || ack.StockRevision <= 0 {
		t.Fatal("unassigned source not acknowledged")
	}
	out = f.command(rental.Checkout, 3)
	out.LocationID = &a
	ack = f.must(t, out)
	if ack.FromLocationID == nil || *ack.FromLocationID != a {
		t.Fatal("source not acknowledged")
	}
	s := f.stock(t)
	if s.UnassignedAvailable != 1 || locationQuantity(*s, &a, "available") != 2 {
		t.Fatal("checkout debited wrong bucket")
	}
	tooMuch := f.command(rental.Checkout, 3)
	tooMuch.LocationID = &a
	_, err = f.execute(tooMuch)
	requireConflict(t, err)
	back := f.command(rental.Checkin, 3)
	back.Disposition = rental.Damaged
	back.LocationID = &b
	ack = f.must(t, back)
	if ack.ToLocationID == nil || *ack.ToLocationID != b {
		t.Fatal("return destination not acknowledged")
	}
	s = f.stock(t)
	if locationQuantity(*s, &b, "blocked") != 3 || s.UnassignedBlocked != 0 {
		t.Fatal("damaged return not located")
	}
	_, err = f.stockCommand(f.repair(t, 1))
	requireConflict(t, err)
	repair := f.repair(t, 2)
	repair.SourceLocationID = &b
	f.mustStock(t, repair)
	s = f.stock(t)
	if locationQuantity(*s, &b, "available") != 2 || locationQuantity(*s, &b, "blocked") != 1 {
		t.Fatal("repair changed physical location")
	}
	assertConserved(t, s)
	_, err = f.stockCommand(f.reconcile(t, 4, 1, 1))
	requireConflict(t, err)
	_, err = f.stockCommand(f.reconcile(t, 7, 5, 0))
	requireConflict(t, err)
	// Moving blocked stock to residual allows an explicit subsequent count.
	f.mustMove(t, f.moveCommand(t, &b, nil, "blocked", 1))
	f.mustStock(t, f.reconcile(t, 7, 5, 0))
	assertConserved(t, f.stock(t))
	back = f.command(rental.Checkin, 2)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	assertConserved(t, f.stock(t))
	var legacy *uuid.UUID
	if err = f.pool.QueryRow(context.Background(), `SELECT location_id FROM equipment WHERE id=$1`, f.equipment).Scan(&legacy); err != nil || legacy != nil {
		t.Fatal("physical command overwrote legacy metadata")
	}
}

func TestLocationCheckoutInferenceAndSourceVerification(t *testing.T) {
	f := rentalTest(t, 3)
	a := uuid.New()
	f.mustMove(t, f.moveCommand(t, nil, &a, "available", 3))
	f.must(t, f.command(rental.Allocate, 3))
	c := f.command(rental.Checkout, 1)
	seen := false
	ack, err := f.repo.Execute(context.Background(), f.tenant, f.actor, c, func(_ context.Context, kind string, id uuid.UUID) error {
		if kind == "location_source" && id == a {
			seen = true
		}
		return nil
	})
	if err != nil || !seen || ack.FromLocationID == nil || *ack.FromLocationID != a {
		t.Fatalf("source inference failed: %+v %v", ack, err)
	}
	c = f.command(rental.Checkout, 1)
	c.SourceUnassigned = true
	_, err = f.execute(c)
	requireConflict(t, err)
	c.LocationID = &a
	_, err = f.execute(c)
	if !apperrors.Is(err, apperrors.ErrBadRequest) {
		t.Fatal("contradictory source accepted")
	}
}

func TestLocationCASRollbackAndPreparation(t *testing.T) {
	f := rentalTest(t, 6)
	a, b := uuid.New(), uuid.New()
	allocation := f.must(t, f.command(rental.Allocate, 6)).Allocation
	bind := f.packing(allocation.ID)
	f.mustPacking(t, bind)
	f.mustPacking(t, packingNext(bind, rental.SetPacked, 6))
	c1 := f.moveCommand(t, nil, &a, "available", 3)
	c2 := c1
	c2.OperationID = uuid.New()
	c2.ToLocationID = &b
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, c := range []rental.LocationCommand{c1, c2} {
		wg.Add(1)
		go func(c rental.LocationCommand) { defer wg.Done(); _, err := f.move(c); errs <- err }(c)
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else {
			requireConflict(t, err)
		}
	}
	if success != 1 {
		t.Fatal("CAS accepted two writes")
	}
	s := f.stock(t)
	if s.PreparedRemaining != 6 || s.QuantityAvailable != 6 {
		t.Fatal("movement modified global preparation")
	}
	before, _ := json.Marshal(s)
	c := f.moveCommand(t, nil, &b, "available", 1)
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox ADD CONSTRAINT reject_location CHECK(event_type<>'stock.move_stock') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.move(c); err == nil {
		t.Fatal("failed outbox accepted")
	}
	after, _ := json.Marshal(f.stock(t))
	if string(before) != string(after) {
		t.Fatal("outbox failure failed to roll back stock")
	}
	var count int
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT COUNT(*) FROM rental_operations WHERE operation_id=$1)+(SELECT COUNT(*) FROM equipment_history WHERE details->>'operation_id'=$1::text)`, c.OperationID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed receipt/history persisted %d %v", count, err)
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox DROP CONSTRAINT reject_location`); err != nil {
		t.Fatal(err)
	}
	f.mustMove(t, c)
	// Inactive equipment can be evacuated; no quantity or serviceability is lost.
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET is_active=false WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	s = f.stock(t)
	source := s.Locations[0].LocationID
	moved := f.mustMove(t, f.moveCommand(t, &source, nil, "available", 1))
	if moved.After.IsActive || moved.After.QuantityAvailable != 6 {
		t.Fatal("inactive movement changed stock or activity")
	}
	assertConserved(t, &moved.After)
}
