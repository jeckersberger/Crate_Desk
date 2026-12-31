package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func (f *rentalFixture) hold(t *testing.T, reference uuid.UUID, source string, quantity int) *domain.EquipmentHold {
	t.Helper()
	wanted := domain.HoldRequest{Source: source, Reason: "Schutzleiter defekt"}
	if quantity > 0 {
		wanted.Quantity = &quantity
	}
	h, err := f.repo.SetHold(context.Background(), f.tenant, f.actor, f.equipment, reference, wanted)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (f *rentalFixture) release(t *testing.T, reference uuid.UUID) *domain.EquipmentHold {
	t.Helper()
	h, err := f.repo.ReleaseHold(context.Background(), f.tenant, f.actor, f.equipment, reference)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (f *rentalFixture) holdHistory(t *testing.T) (set, released int) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(), `SELECT COUNT(*) FILTER (WHERE action='hold.set'),COUNT(*) FILTER (WHERE action='hold.released') FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND user_id=$3`, f.tenant, f.equipment, f.actor).Scan(&set, &released); err != nil {
		t.Fatal(err)
	}
	return
}

func (f *rentalFixture) dispatch(r *rental.CaseDispatchReceipt, action string, c rental.CaseDispatchCommand) (*rental.CaseDispatchReceipt, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return f.repo.ExecuteCaseDispatch(context.Background(), f.tenant, f.actor, &r.Dispatch.ID, action, raw, allowLocation)
}

func isBadRequest(err error) bool {
	var app *apperrors.AppError
	return errors.As(err, &app) && app.HTTPStatus == 400
}

// requireHeld checks that the rejection names the reason of the hold.
func requireHeld(t *testing.T, err error) {
	t.Helper()
	requireConflict(t, err)
	if !strings.Contains(err.Error(), "gesperrt") || !strings.Contains(err.Error(), "Schutzleiter defekt") {
		t.Fatalf("hold is not named: %v", err)
	}
}

func TestHoldIsIdempotentAuditedAndTenantScoped(t *testing.T) {
	f := rentalTest(t, 5)
	ctx, reference := context.Background(), uuid.New()
	first := f.hold(t, reference, domain.HoldECheck, 0)
	if !first.Active || first.Quantity != 5 || *first.CreatedBy != f.actor {
		t.Fatalf("whole stock is the default: %+v", first)
	}
	if again := f.hold(t, reference, domain.HoldECheck, 5); !again.UpdatedAt.Equal(*first.UpdatedAt) {
		t.Fatal("repeated request changed the hold")
	}
	if changed := f.hold(t, reference, domain.HoldECheck, 2); changed.Quantity != 2 || !changed.CreatedAt.Equal(*first.CreatedAt) {
		t.Fatalf("changed quantity: %+v", changed)
	}
	if set, _ := f.holdHistory(t); set != 2 {
		t.Fatalf("%d history entries for two states", set)
	}
	six := 6
	if _, err := f.repo.SetHold(ctx, f.tenant, f.actor, f.equipment, reference, domain.HoldRequest{Source: domain.HoldECheck, Quantity: &six}); !isBadRequest(err) {
		t.Fatalf("held more than the stock: %v", err)
	}
	_, err := f.repo.SetHold(ctx, f.tenant, f.actor, f.equipment, reference, domain.HoldRequest{Source: domain.HoldRepair})
	requireConflict(t, err)

	stranger := uuid.New()
	if _, err := f.repo.SetHold(ctx, stranger, f.actor, f.equipment, uuid.New(), domain.HoldRequest{Source: domain.HoldRepair}); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant set a hold: %v", err)
	}
	if _, err := f.repo.ReleaseHold(ctx, stranger, f.actor, f.equipment, reference); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant released a hold: %v", err)
	}
	if _, err := f.repo.Holds(ctx, stranger, f.equipment, true); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant read holds: %v", err)
	}

	item, err := NewEquipmentRepo(f.pool).GetByID(ctx, f.equipment, f.tenant)
	if err != nil || item.QuantityHeld != 2 || len(item.Holds) != 1 || item.Holds[0].Reason != "Schutzleiter defekt" {
		t.Fatalf("equipment without hold: %+v %v", item, err)
	}
	items, _, err := NewEquipmentRepo(f.pool).List(ctx, f.tenant, domain.EquipmentFilter{Page: 1, PerPage: 10})
	if err != nil || len(items) != 1 || items[0].QuantityHeld != 2 {
		t.Fatalf("list without hold: %+v %v", items, err)
	}

	for held, want := range map[bool]int64{true: 1, false: 0} {
		if _, total, err := NewEquipmentRepo(f.pool).List(ctx, f.tenant, domain.EquipmentFilter{Held: &held, Page: 1, PerPage: 10}); err != nil || total != want {
			t.Fatalf("filter held=%t: %d %v", held, total, err)
		}
	}

	gone := f.release(t, reference)
	held := true
	if _, total, err := NewEquipmentRepo(f.pool).List(ctx, f.tenant, domain.EquipmentFilter{Held: &held, Page: 1, PerPage: 10}); err != nil || total != 0 {
		t.Fatalf("released item is still listed as held: %d %v", total, err)
	}
	if gone.Active || gone.ReleasedBy == nil || *gone.ReleasedBy != f.actor || gone.ReleasedAt == nil {
		t.Fatalf("release without trace: %+v", gone)
	}
	if again := f.release(t, reference); again.Active || !again.ReleasedAt.Equal(*gone.ReleasedAt) {
		t.Fatalf("second release: %+v", again)
	}
	if unknown := f.release(t, uuid.New()); unknown.Active {
		t.Fatal("unknown reference is held")
	}
	if set, released := f.holdHistory(t); set != 2 || released != 1 {
		t.Fatalf("history: %d set, %d released", set, released)
	}
	events, total, err := f.repo.HoldHistory(ctx, f.tenant, f.equipment, 1, 2)
	if err != nil || total != 3 || len(events) != 2 || events[0].Action != "hold.released" || events[0].ActorID != f.actor || events[1].Hold.Quantity != 2 || events[1].Hold.Reason != "Schutzleiter defekt" {
		t.Fatalf("hold history: %+v %d %v", events, total, err)
	}
	if last, _, err := f.repo.HoldHistory(ctx, f.tenant, f.equipment, 2, 2); err != nil || len(last) != 1 || last[0].Hold.Quantity != 5 {
		t.Fatalf("second history page: %+v %v", last, err)
	}
	if _, _, err := f.repo.HoldHistory(ctx, stranger, f.equipment, 1, 10); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant read the history: %v", err)
	}
	active, err := f.repo.Holds(ctx, f.tenant, f.equipment, false)
	if err != nil || len(active) != 0 {
		t.Fatalf("released hold is still active: %+v %v", active, err)
	}
	all, err := f.repo.Holds(ctx, f.tenant, f.equipment, true)
	if err != nil || len(all) != 1 {
		t.Fatalf("released hold is lost: %+v %v", all, err)
	}
	if reopened := f.hold(t, reference, domain.HoldECheck, 1); !reopened.Active || reopened.ReleasedAt != nil {
		t.Fatalf("reopened hold: %+v", reopened)
	}
}

func TestHoldStopsEveryWayOutButNotTheReturn(t *testing.T) {
	f := rentalTest(t, 3)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	later := today.AddDate(0, 0, 20)
	a := f.must(t, f.command(rental.Allocate, 3)).Allocation
	bind := f.packing(a.ID)
	f.mustPacking(t, bind)
	pack := packingNext(bind, rental.SetPacked, 1)
	f.mustPacking(t, pack)
	f.must(t, f.command(rental.Checkout, 1))

	reference := uuid.New()
	f.hold(t, reference, domain.HoldECheck, 0)
	f.assertFree(t, "gesperrt", later, later.AddDate(0, 0, 1), 0)
	requireHeld(t, f.reserve(later, later.AddDate(0, 0, 1), 1))
	_, err := f.executePacking(packingNext(pack, rental.SetPacked, 2))
	requireHeld(t, err)
	_, err = f.execute(f.command(rental.Checkout, 1))
	requireHeld(t, err)
	adhoc := f.command(rental.Allocate, 1)
	other := uuid.New()
	adhoc.ProjectID = &other
	_, err = f.execute(adhoc)
	requireHeld(t, err)

	// The accepted booking stays and is reported.
	stock := f.stock(t)
	if stock.QuantityHeld != 3 || len(stock.Conflicts) == 0 || stock.Conflicts[0].Code != "COMMITTED_STOCK_SHORTAGE" {
		t.Fatalf("missing conflict: %+v", stock)
	}
	shortages, err := NewAvailabilityRepo(f.pool).ListShortages(context.Background(), f.tenant, today, today.AddDate(0, 0, 2))
	if err != nil || len(shortages) != 1 || shortages[0].Missing != 3 || shortages[0].Projects[0].ProjectID != f.project {
		t.Fatalf("missing shortage: %+v %v", shortages, err)
	}

	back := f.command(rental.Checkin, 1)
	back.Disposition = rental.Serviceable
	if r := f.must(t, back); r.QuantityAvailable != 3 {
		t.Fatalf("return with a hold: %+v", r)
	}
	f.release(t, reference)
	f.mustPacking(t, packingNext(pack, rental.SetPacked, 2))
	f.must(t, f.command(rental.Checkout, 1))
}

func TestHoldLeavesTheRestOfAQuantityItem(t *testing.T) {
	f := rentalTest(t, 10)
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 5)
	f.hold(t, uuid.New(), domain.HoldRepair, 2)
	f.hold(t, uuid.New(), domain.HoldECheck, 1)
	f.assertFree(t, "Teilmenge", day, day.AddDate(0, 0, 1), 7)
	requireHeld(t, f.reserve(day, day.AddDate(0, 0, 1), 8))
	if err := f.reserve(day, day.AddDate(0, 0, 1), 7); err != nil {
		t.Fatal(err)
	}
}

func TestStockCorrectionDoesNotLiftAHold(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 5)
	f.must(t, f.command(rental.Allocate, 1))
	f.must(t, f.command(rental.Checkout, 1))
	back := f.command(rental.Checkin, 1)
	back.Disposition, back.Notes = rental.Damaged, "Gehäuse"
	f.must(t, back)
	reference := uuid.New()
	f.hold(t, reference, domain.HoldRepair, 1)

	one, revision := 1, f.stock(t).StockRevision
	if _, err := f.repo.ExecuteStock(ctx, f.tenant, f.actor, f.equipment, rental.StockCommand{OperationID: uuid.New(), Action: rental.ReleaseRepaired, ExpectedRevision: &revision, Quantity: &one, Reason: "Freigabe"}); err != nil {
		t.Fatal(err)
	}
	f.assertFree(t, "Reparaturfreigabe bei offener Sperre", day, day.AddDate(0, 0, 1), 0)

	revision = f.stock(t).StockRevision
	zero, condition, state := 0, "good", "ready"
	if _, err := f.repo.ExecuteStock(ctx, f.tenant, f.actor, f.equipment, rental.StockCommand{OperationID: uuid.New(), Action: rental.ReconcileStock, ExpectedRevision: &revision, QuantityTotal: &one, QuantityAvailable: &one, QuantityBlocked: &zero, Condition: &condition, ServiceState: &state, Reason: "Abgleich"}); err != nil {
		t.Fatal(err)
	}
	f.assertFree(t, "Abgleich bei offener Sperre", day, day.AddDate(0, 0, 1), 0)
	requireHeld(t, f.reserve(day, day.AddDate(0, 0, 1), 1))
	f.release(t, reference)
	f.assertFree(t, "Sperre aufgehoben", day, day.AddDate(0, 0, 1), 1)
}

func TestHoldStopsCaseDispatch(t *testing.T) {
	f := rentalTest(t, 10)
	reference := uuid.New()
	created := newDispatch(t, f, 3)
	f.hold(t, reference, domain.HoldECheck, 8)
	_, err := f.dispatch(created, "prepare", caseCommand(created.Dispatch, "prepare"))
	requireHeld(t, err)
	f.release(t, reference)
	prepared := dispatchExec(t, f, &created.Dispatch.ID, "prepare", caseCommand(created.Dispatch, "prepare"))
	quantity := int64(3)
	checked := checkDispatch(t, f, prepared, &quantity)
	f.hold(t, reference, domain.HoldECheck, 8)
	issue := caseCommand(checked.Dispatch, "checkout")
	issue.CheckID, issue.CheckSHA256, issue.AcknowledgedWarningIDs = &checked.Dispatch.Check.ID, checked.Dispatch.Check.SHA256, []string{}
	issue.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: f.stock(t).StockRevision}}
	_, err = f.dispatch(checked, "checkout", issue)
	requireHeld(t, err)
	f.release(t, reference)
	issue.OperationID = uuid.New()
	issued := dispatchExec(t, f, &checked.Dispatch.ID, "checkout", issue)

	// A hold during the job never stops the case from coming back.
	f.hold(t, reference, domain.HoldECheck, 0)
	back := caseCommand(issued.Dispatch, "return")
	back.Returns = []rental.CaseDispatchReturn{{EquipmentID: f.equipment, Quantity: 3, Disposition: rental.Serviceable}}
	returned := true
	back.ContainerReturned = &returned
	back.ExpectedStockRevisions = []rental.TransferStockRevision{{EquipmentID: f.equipment, ExpectedRevision: f.stock(t).StockRevision}}
	if r := dispatchExec(t, f, &issued.Dispatch.ID, "return", back); r.Dispatch.Status != "returned" {
		t.Fatalf("case return with a hold: %+v", r.Dispatch)
	}
}

// Every issue either happened before the hold or is rejected by it.
func TestHoldAndCheckoutRace(t *testing.T) {
	f := rentalTest(t, 20)
	reference := uuid.New()
	var wg sync.WaitGroup
	var mu sync.Mutex
	issued, rejected, start := 0, 0, make(chan struct{})
	for range 20 {
		project := uuid.New()
		plan, c := f.command(rental.Allocate, 1), f.command(rental.Checkout, 1)
		plan.ProjectID, c.ProjectID = &project, &project
		f.must(t, plan)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.execute(c)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				issued++
			} else if strings.Contains(err.Error(), "gesperrt") {
				rejected++
			} else {
				t.Error(err)
			}
		}()
	}
	issuedBefore := -1
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		quantity := 20
		h, err := f.repo.SetHold(context.Background(), f.tenant, f.actor, f.equipment, reference, domain.HoldRequest{Source: domain.HoldECheck, Quantity: &quantity, Reason: "Schutzleiter defekt"})
		if err != nil || !h.Active {
			t.Errorf("hold lost the race: %v", err)
			return
		}
		// Nothing leaves once the hold is confirmed.
		stock, err := f.repo.Stock(context.Background(), f.tenant, f.equipment)
		if err != nil {
			t.Error(err)
			return
		}
		issuedBefore = int(stock.QuantityOutstanding)
	}()
	close(start)
	wg.Wait()
	t.Logf("%d of 20 issued before the hold", issued)
	if stock := f.stock(t); int(stock.QuantityOutstanding) != issued || issued != issuedBefore || issued+rejected != 20 {
		t.Fatalf("%d issued, %d confirmed with the hold, stock %+v", issued, issuedBefore, stock)
	}
}

func TestConcurrentHoldRequestsKeepOneEntry(t *testing.T) {
	f := rentalTest(t, 4)
	reference := uuid.New()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			quantity := 2
			if _, err := f.repo.SetHold(context.Background(), f.tenant, f.actor, f.equipment, reference, domain.HoldRequest{Source: domain.HoldRepair, Quantity: &quantity, Reason: "Lüfter"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if set, _ := f.holdHistory(t); set != 1 || f.stock(t).QuantityHeld != 2 {
		t.Fatalf("%d history entries, stock %+v", set, f.stock(t))
	}
}
