package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sync"
	"testing"
	"time"
)

func stockInt(n int) *int        { return &n }
func stockText(s string) *string { return &s }
func (f *rentalFixture) stock(t *testing.T) *rental.StockSnapshot {
	t.Helper()
	s, err := f.repo.Stock(context.Background(), f.tenant, f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func (f *rentalFixture) reconcile(t *testing.T, total, available, blocked int) rental.StockCommand {
	t.Helper()
	s := f.stock(t)
	return rental.StockCommand{OperationID: uuid.New(), Action: rental.ReconcileStock, ExpectedRevision: &s.StockRevision, Reason: "Physical count verified", QuantityTotal: stockInt(total), QuantityAvailable: stockInt(available), QuantityBlocked: stockInt(blocked), Condition: stockText("operational"), ServiceState: stockText("ready")}
}
func (f *rentalFixture) stockCommand(c rental.StockCommand) (*rental.StockResult, error) {
	return f.repo.ExecuteStock(context.Background(), f.tenant, f.actor, f.equipment, c)
}
func (f *rentalFixture) mustStock(t *testing.T, c rental.StockCommand) *rental.StockResult {
	t.Helper()
	result, err := f.stockCommand(c)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func (f *rentalFixture) repair(t *testing.T, quantity int) rental.StockCommand {
	t.Helper()
	s := f.stock(t)
	return rental.StockCommand{OperationID: uuid.New(), Action: rental.ReleaseRepaired, ExpectedRevision: &s.StockRevision, Reason: "Repair and inspection passed", Quantity: stockInt(quantity)}
}
func TestStockReconcileKeepsOutstandingAndExactReplay(t *testing.T) {
	f := rentalTest(t, 5)
	a := f.must(t, f.command(rental.Allocate, 4)).Allocation
	f.must(t, f.command(rental.Checkout, 2))
	c := f.reconcile(t, 4, 1, 1)
	result := f.mustStock(t, c)
	if result.After.QuantityOutstanding != 2 || result.After.StockRevision != result.Before.StockRevision+1 || result.After.ReconciliationRequired {
		t.Fatalf("invalid result %+v", result)
	}
	beforeRows, err := f.repo.List(context.Background(), f.tenant, f.project, true)
	if err != nil {
		t.Fatal(err)
	}
	back := f.command(rental.Checkin, 1)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	replay := f.mustStock(t, c)
	one, _ := json.Marshal(result)
	two, _ := json.Marshal(replay)
	if string(one) != string(two) {
		t.Fatal("receipt changed after later movement")
	}
	current := f.stock(t)
	if current.QuantityOutstanding != 1 || current.QuantityAvailable != 2 || current.StockRevision != result.After.StockRevision+1 {
		t.Fatal("replay rewrote stock")
	}
	if len(beforeRows) != 1 || beforeRows[0].ID != a.ID || beforeRows[0].CheckedOut != 2 || beforeRows[0].Returned != 0 {
		t.Fatal("reconcile changed allocation history")
	}
	altered := c
	altered.Reason = "different reason"
	_, err = f.stockCommand(altered)
	requireConflict(t, err)
	_, err = f.repo.ExecuteStock(context.Background(), f.tenant, f.actor, uuid.New(), c)
	requireConflict(t, err)
	_, err = f.repo.Stock(context.Background(), uuid.New(), f.equipment)
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("snapshot tenant leak")
	}
	_, err = f.repo.StockHistory(context.Background(), uuid.New(), f.equipment)
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("history tenant leak")
	}
	history, err := f.repo.StockHistory(context.Background(), f.tenant, f.equipment)
	found := false
	for _, entry := range history {
		if entry.Result.OperationID == c.OperationID && entry.ActorID == f.actor {
			found = true
			break
		}
	}
	if err != nil || len(history) != 3 || !found {
		t.Fatalf("history %+v %v", history, err)
	}
}
func TestStockRepairRetainsDamagedReturnHistoryAndGlobalHolds(t *testing.T) {
	f := rentalTest(t, 3)
	f.must(t, f.command(rental.Allocate, 3))
	f.must(t, f.command(rental.Checkout, 3))
	back := f.command(rental.Checkin, 3)
	back.Disposition = rental.Damaged
	f.must(t, back)
	s := f.stock(t)
	if s.Status != "damaged" || s.Condition != "operational" || s.QuantityBlocked != 3 {
		t.Fatal("fixture not damage-derived")
	}
	first := f.mustStock(t, f.repair(t, 1))
	if first.After.QuantityAvailable != 1 || first.After.QuantityBlocked != 2 || first.After.Status != "available" {
		t.Fatal("repair did not free blocked stock")
	}
	f.mustStock(t, f.repair(t, 2))
	rows, _ := f.repo.List(context.Background(), f.tenant, f.project, true)
	if rows[0].ReturnedDamaged != 3 || rows[0].Returned != 0 {
		t.Fatal("repair rewrote return history")
	}
	_, err := f.stockCommand(f.repair(t, 1))
	requireConflict(t, err)
	for _, hold := range []struct {
		condition, state string
		active           bool
	}{{"damaged", "ready", true}, {"decommissioned", "ready", true}, {"operational", "maintenance", true}, {"operational", "retired", true}, {"operational", "ready", false}} {
		c := f.reconcile(t, 3, 0, 3)
		c.Condition = stockText(hold.condition)
		c.ServiceState = stockText(hold.state)
		f.mustStock(t, c)
		if _, err = f.pool.Exec(context.Background(), `UPDATE equipment SET is_active=$2 WHERE id=$1`, f.equipment, hold.active); err != nil {
			t.Fatal(err)
		}
		_, err = f.stockCommand(f.repair(t, 1))
		requireConflict(t, err)
	}
}
func TestStockLegacyRequiresPhysicalEvidenceAndGenericGuards(t *testing.T) {
	f := rentalTest(t, 1)
	if _, err := f.pool.Exec(context.Background(), `UPDATE equipment SET condition='damaged',status='checked_out' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	if !f.stock(t).ReconciliationRequired {
		t.Fatal("legacy contradiction hidden")
	}
	_, err := f.stockCommand(f.repair(t, 1))
	requireConflict(t, err)
	eq := NewEquipmentRepo(f.pool)
	requireConflict(t, eq.UpdateCondition(context.Background(), f.equipment, f.tenant, "operational"))
	requireConflict(t, eq.UpdateStatus(context.Background(), f.equipment, f.tenant, "available"))
	c := f.reconcile(t, 1, 0, 1)
	c.Condition = stockText("damaged")
	result := f.mustStock(t, c)
	if result.After.ReconciliationRequired || result.After.QuantityOutstanding != 0 {
		t.Fatal("invented legacy checkout")
	}
	c = f.reconcile(t, 1, 0, 1)
	f.mustStock(t, c)
	f.mustStock(t, f.repair(t, 1))
	if err := eq.UpdateCondition(context.Background(), f.equipment, f.tenant, "operational"); err != nil {
		t.Fatal("no-op condition rejected")
	}
	c = f.reconcile(t, 0, 0, 0)
	result = f.mustStock(t, c)
	if result.After.QuantityTotal != 0 || result.After.Status != "available" {
		t.Fatal("zero physical stock not supported")
	}
	fresh, err := eq.GetByID(context.Background(), f.equipment, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Name = "Metadata on zero stock"
	if err = eq.Update(context.Background(), fresh); err != nil {
		t.Fatal(err)
	}
}
func TestStockNoopCASConcurrentCommandsAndRollback(t *testing.T) {
	f := rentalTest(t, 2)
	first := f.reconcile(t, 2, 2, 0)
	ack := f.mustStock(t, first)
	if ack.After.StockRevision != ack.Before.StockRevision+1 {
		t.Fatal("inspection did not advance revision")
	}
	c1 := f.reconcile(t, 2, 1, 1)
	c2 := c1
	c2.OperationID = uuid.New()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, c := range []rental.StockCommand{c1, c2} {
		wg.Add(1)
		go func(c rental.StockCommand) { defer wg.Done(); _, err := f.stockCommand(c); errs <- err }(c)
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		} else {
			requireConflict(t, err)
		}
	}
	if successes != 1 {
		t.Fatal("CAS allowed concurrent writes")
	}
	before := f.stock(t)
	c := f.reconcile(t, 2, 2, 0)
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox ADD CONSTRAINT reject_stock CHECK(event_type<>'stock.reconcile_stock') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.stockCommand(c); err == nil {
		t.Fatal("outbox failure acknowledged")
	}
	after := f.stock(t)
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(after)
	if string(a) != string(b) {
		t.Fatal("outbox failure did not roll back stock")
	}
	var count int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM rental_operations WHERE operation_id=$1`, c.OperationID).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed command receipt persisted")
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox DROP CONSTRAINT reject_stock`); err != nil {
		t.Fatal(err)
	}
	f.mustStock(t, c)
}
func TestStockReconcileReportsPlanningAndPackingShortagesWithoutChangingPlans(t *testing.T) {
	f := rentalTest(t, 5)
	a := f.must(t, f.command(rental.Allocate, 4)).Allocation
	bind := f.packing(a.ID)
	f.mustPacking(t, bind)
	packed := packingNext(bind, rental.SetPacked, 4)
	f.mustPacking(t, packed)
	before, _ := f.repo.ListPacking(context.Background(), f.tenant, &f.project, &bind.PacklistID)
	c := f.reconcile(t, 3, 2, 1)
	ack := f.mustStock(t, c)
	if len(ack.After.Conflicts) != 2 || ack.After.PreparedRemaining != 4 || ack.After.QuantityAvailable != 2 {
		t.Fatalf("shortages hidden %+v", ack.After)
	}
	after, _ := f.repo.ListPacking(context.Background(), f.tenant, &f.project, &bind.PacklistID)
	aJSON, _ := json.Marshal(before)
	bJSON, _ := json.Marshal(after)
	if string(aJSON) != string(bJSON) {
		t.Fatal("stocktake silently changed plan/packing")
	}
	_, err := f.execute(f.command(rental.Checkout, 3))
	requireConflict(t, err)
}
func TestStockConflictIntervalsIgnorePastButExtendOutstanding(t *testing.T) {
	now := time.Now().UTC()
	pastStart, pastEnd := now.Add(-2*time.Hour), now.Add(-time.Hour)
	futureStart, futureEnd := now.Add(time.Hour), now.Add(2*time.Hour)
	rows := []rental.Allocation{{Quantity: 50, StartsAt: &pastStart, EndsAt: &pastEnd}, {Quantity: 3, StartsAt: &futureStart, EndsAt: &futureEnd}, {Quantity: 4, StartsAt: &futureEnd}}
	if peak := stockCommittedPeak(rows, now, false); peak != 4 {
		t.Fatalf("past/sequential demand peak %d", peak)
	}
	rows[0].Quantity = 2
	rows[0].CheckedOut = 2
	rows[0].Outstanding = 2
	if peak := stockCommittedPeak(rows, now, false); peak != 6 {
		t.Fatalf("overdue extension omitted: %d", peak)
	}
}

func TestStockReconcileRaceWithCheckoutPreservesCustody(t *testing.T) {
	f := rentalTest(t, 2)
	f.must(t, f.command(rental.Allocate, 2))
	reconcile := f.reconcile(t, 1, 1, 0)
	checkout := f.command(rental.Checkout, 2)
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() { <-start; _, err := f.stockCommand(reconcile); results <- err }()
	go func() { <-start; _, err := f.execute(checkout); results <- err }()
	close(start)
	successes := 0
	for i := 0; i < 2; i++ {
		if err := <-results; err == nil {
			successes++
		} else {
			requireConflict(t, err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent stocktake/checkout successes=%d", successes)
	}
	s := f.stock(t)
	if s.QuantityTotal != s.QuantityAvailable+s.QuantityBlocked+s.QuantityOutstanding || s.ReconciliationRequired {
		t.Fatalf("custody balance lost %+v", s)
	}
	if !((s.QuantityTotal == 1 && s.QuantityAvailable == 1 && s.QuantityOutstanding == 0) || (s.QuantityTotal == 2 && s.QuantityAvailable == 0 && s.QuantityOutstanding == 2)) {
		t.Fatalf("unexpected race outcome %+v", s)
	}
}
func TestStockHistoryRetainsLatestFiftyAcceptedCommands(t *testing.T) {
	f := rentalTest(t, 1)
	var last uuid.UUID
	for i := 0; i < 51; i++ {
		c := f.reconcile(t, 1, 1, 0)
		f.mustStock(t, c)
		last = c.OperationID
	}
	entries, err := f.repo.StockHistory(context.Background(), f.tenant, f.equipment)
	if err != nil || len(entries) != 50 || entries[0].Result.OperationID != last {
		t.Fatalf("history limit/order incorrect: %d %v", len(entries), err)
	}
	for _, entry := range entries {
		if entry.ActorID != f.actor || entry.Reason == "" || entry.Result.After.StockRevision != entry.Result.Before.StockRevision+1 {
			t.Fatal("history lacks atomic acceptance proof")
		}
	}
	var operations, audit, outbox int
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM rental_operations),(SELECT count(*) FROM equipment_history WHERE action='stock.reconcile_stock'),(SELECT count(*) FROM rental_outbox WHERE event_type='stock.reconcile_stock')`).Scan(&operations, &audit, &outbox); err != nil || operations != 51 || audit != 51 || outbox != 51 {
		t.Fatalf("lost atomic stock history: %d/%d/%d %v", operations, audit, outbox, err)
	}
}
