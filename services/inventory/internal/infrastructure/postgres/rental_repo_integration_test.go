package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

type rentalFixture struct {
	pool                              *pgxpool.Pool
	repo                              *RentalRepo
	tenant, actor, equipment, project uuid.UUID
}

func rentalTest(t *testing.T, total int) *rentalFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for rental transaction tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	schema := "rental_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE")
		admin.Close()
		if err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	f := &rentalFixture{pool: pool, repo: NewRentalRepo(pool), tenant: uuid.New(), actor: uuid.New(), equipment: uuid.New(), project: uuid.New()}
	if _, err = pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES ($1,$2,'Rental test','available','operational',$3,$3,true)`, f.equipment, f.tenant, total); err != nil {
		t.Fatal(err)
	}
	return f
}
func (f *rentalFixture) command(action string, quantity int) rental.Command {
	return rental.Command{OperationID: uuid.New(), Action: action, ProjectID: &f.project, EquipmentID: f.equipment, Quantity: quantity}
}
func (f *rentalFixture) execute(c rental.Command) (*rental.Result, error) {
	return f.repo.Execute(context.Background(), f.tenant, f.actor, c, func(context.Context, string, uuid.UUID) error { return nil })
}
func (f *rentalFixture) must(t *testing.T, c rental.Command) *rental.Result {
	t.Helper()
	r, err := f.execute(c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func requireConflict(t *testing.T, err error) {
	t.Helper()
	var app *apperrors.AppError
	if !errors.As(err, &app) || app.HTTPStatus != 409 {
		t.Fatalf("wanted conflict; got %v", err)
	}
}

func TestRentalLifecycleAndConcurrentRetry(t *testing.T) {
	f := rentalTest(t, 5)
	f.must(t, f.command(rental.Allocate, 5))
	checkout := f.command(rental.Checkout, 3)
	var wg sync.WaitGroup
	results := make(chan *rental.Result, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := f.execute(checkout)
			if err != nil {
				errs <- err
			} else {
				results <- r
			}
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var original []byte
	for r := range results {
		raw, _ := json.Marshal(r)
		if original == nil {
			original = raw
		}
		if string(raw) != string(original) {
			t.Error("retries must preserve the entire original result")
		}
		if r.QuantityAvailable != 2 || r.Allocation.Outstanding != 3 {
			t.Errorf("wrong stock: %+v", r)
		}
	}
	otherActor := uuid.New()
	retry, err := f.repo.Execute(context.Background(), f.tenant, otherActor, checkout, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(retry)
	if string(raw) != string(original) {
		t.Fatal("actor-neutral retry changed result")
	}
	checkout.Quantity = 2
	_, err = f.execute(checkout)
	requireConflict(t, err)
	wrong := f.command(rental.Checkin, 1)
	p := uuid.New()
	wrong.ProjectID = &p
	wrong.Disposition = rental.Serviceable
	_, err = f.execute(wrong)
	requireConflict(t, err)
	damaged := f.command(rental.Checkin, 1)
	damaged.Disposition = rental.Damaged
	r := f.must(t, damaged)
	if r.QuantityAvailable != 2 || r.QuantityBlocked != 1 || r.Allocation.Outstanding != 2 {
		t.Fatalf("bad damaged return: %+v", r)
	}
	good := f.command(rental.Checkin, 2)
	good.Disposition = rental.Serviceable
	good.ProjectID = nil
	r = f.must(t, good)
	if r.QuantityAvailable != 4 || r.Allocation.Outstanding != 0 {
		t.Fatalf("bad serviceable return: %+v", r)
	}
	_, err = f.execute(f.command(rental.Release, 0))
	if err != nil {
		t.Fatal(err)
	}
	over := f.command(rental.Checkin, 1)
	over.Disposition = rental.Serviceable
	_, err = f.execute(over)
	requireConflict(t, err)
	var total, ops, hist, outbox int
	if err = f.pool.QueryRow(context.Background(), `SELECT quantity_total,(SELECT COUNT(*) FROM rental_operations),(SELECT COUNT(*) FROM equipment_history),(SELECT COUNT(*) FROM rental_outbox) FROM equipment WHERE id=$1`, f.equipment).Scan(&total, &ops, &hist, &outbox); err != nil {
		t.Fatal(err)
	}
	if total != 5 || ops != 5 || hist != ops || outbox != ops {
		t.Fatalf("atomic ledger: total=%d ops=%d history=%d outbox=%d", total, ops, hist, outbox)
	}
}

func TestRentalPhysicalMovementsAppearInStockHistory(t *testing.T) {
	f := rentalTest(t, 2)
	f.must(t, f.command(rental.Allocate, 1))
	checkout := f.command(rental.Checkout, 1)
	checkout.Notes = "Ausgabe an Testprojekt"
	out := f.must(t, checkout)
	checkin := f.command(rental.Checkin, 1)
	checkin.Disposition = rental.Serviceable
	checkin.Notes = "Rücknahme geprüft"
	in := f.must(t, checkin)
	history, err := f.repo.StockHistory(context.Background(), f.tenant, f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].Result.Action != rental.Checkin || history[1].Result.Action != rental.Checkout {
		t.Fatalf("physical history missing or unordered: %+v", history)
	}
	if history[0].Reason != checkin.Notes || history[1].Reason != checkout.Notes || history[0].ActorID != f.actor || history[1].ActorID != f.actor {
		t.Fatalf("physical history lost reason or actor: %+v", history)
	}
	if history[1].Result.Before.QuantityAvailable != 2 || history[1].Result.After.QuantityAvailable != 1 ||
		history[0].Result.Before.QuantityAvailable != 1 || history[0].Result.After.QuantityAvailable != 2 ||
		history[1].Result.After.StockRevision != out.StockRevision || history[0].Result.After.StockRevision != in.StockRevision {
		t.Fatalf("physical history lost stock evidence: %+v", history)
	}
}

func TestRentalConcurrentCheckoutNeverOverdraws(t *testing.T) {
	f := rentalTest(t, 1)
	f.must(t, f.command(rental.Allocate, 1))
	var wg sync.WaitGroup
	out := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := f.execute(f.command(rental.Checkout, 1)); out <- err }()
	}
	wg.Wait()
	close(out)
	success := 0
	for err := range out {
		if err == nil {
			success++
		} else {
			requireConflict(t, err)
		}
	}
	if success != 1 {
		t.Fatalf("expected one stock move, got %d", success)
	}
	release := f.command(rental.Release, 0)
	_, err := f.execute(release)
	requireConflict(t, err)
}

func TestRentalSourceUnassignedCheckoutCreatesManualAllocation(t *testing.T) {
	f := rentalTest(t, 2)
	out := f.command(rental.Checkout, 1)
	out.SourceUnassigned = true
	ack := f.must(t, out)
	if ack.Allocation.ID == uuid.Nil || ack.Allocation.ProjectID != f.project || ack.Allocation.EquipmentID != f.equipment || ack.Allocation.SourceKind != "manual" || ack.Allocation.Quantity != 1 || ack.Allocation.Outstanding != 1 || ack.QuantityAvailable != 1 {
		t.Fatalf("adhoc checkout allocation invalid: %+v", ack)
	}
	back := f.command(rental.Checkin, 1)
	back.ProjectID = nil
	back.Disposition = rental.Serviceable
	returned := f.must(t, back)
	if returned.Allocation.ID != ack.Allocation.ID || returned.Allocation.Outstanding != 0 || returned.QuantityAvailable != 2 {
		t.Fatalf("adhoc return invalid: %+v", returned)
	}
}

func TestRentalSourceUnassignedCheckoutUsesExistingReservationAllocation(t *testing.T) {
	f := rentalTest(t, 1)
	allocated := f.must(t, f.command(rental.Allocate, 1))
	requirement := uuid.New()
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO rental_requirements(tenant_id,id,project_id,equipment_id,kind,quantity,starts_at,ends_at,status,revision,allocation_id) VALUES($1,$2,$3,$4,'reservation',1,NOW(),NOW()+interval '1 day','confirmed',1,$5)`, f.tenant, requirement, f.project, f.equipment, allocated.Allocation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE rental_allocations SET requirement_id=$1, source_kind='reservation' WHERE id=$2`, requirement, allocated.Allocation.ID); err != nil {
		t.Fatal(err)
	}
	out := f.command(rental.Checkout, 1)
	out.SourceUnassigned = true
	ack := f.must(t, out)
	if ack.Allocation.ID != allocated.Allocation.ID || ack.Allocation.RequirementID == nil || *ack.Allocation.RequirementID != requirement || ack.Allocation.SourceKind != "reservation" || ack.Allocation.CheckedOut != 1 || ack.Allocation.Outstanding != 1 {
		t.Fatalf("reservation checkout allocation invalid: %+v", ack.Allocation)
	}
}

func TestRentalSourceUnassignedCheckoutFallsBackAfterReturnedAllocation(t *testing.T) {
	f := rentalTest(t, 2)
	allocated := f.must(t, f.command(rental.Allocate, 1))
	out := f.command(rental.Checkout, 1)
	out.SourceUnassigned = true
	first := f.must(t, out)
	if first.Allocation.ID != allocated.Allocation.ID {
		t.Fatalf("first checkout should use existing allocation: %+v", first.Allocation)
	}
	back := f.command(rental.Checkin, 1)
	back.ProjectID = nil
	back.Disposition = rental.Serviceable
	returned := f.must(t, back)
	if returned.Allocation.ID != allocated.Allocation.ID || returned.Allocation.Outstanding != 0 {
		t.Fatalf("return should close existing allocation: %+v", returned.Allocation)
	}
	next := f.command(rental.Checkout, 1)
	next.SourceUnassigned = true
	adhoc := f.must(t, next)
	if adhoc.Allocation.ID == allocated.Allocation.ID || adhoc.Allocation.SourceKind != "manual" || adhoc.Allocation.Quantity != 1 || adhoc.Allocation.Outstanding != 1 || adhoc.QuantityAvailable != 1 {
		t.Fatalf("adhoc fallback allocation invalid: %+v", adhoc)
	}
}

func TestRentalAtomicRollbackAndTenantIsolation(t *testing.T) {
	f := rentalTest(t, 2)
	f.must(t, f.command(rental.Allocate, 2))
	c := f.command(rental.Checkout, 1)
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox ADD CONSTRAINT force_failure CHECK (event_type <> 'rental.checkout')`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.execute(c); err == nil {
		t.Fatal("expected outbox failure")
	}
	var available, count, checked int
	if err := f.pool.QueryRow(context.Background(), `SELECT quantity_available,(SELECT COUNT(*) FROM rental_operations),(SELECT checked_out FROM rental_allocations LIMIT 1) FROM equipment WHERE id=$1`, f.equipment).Scan(&available, &count, &checked); err != nil {
		t.Fatal(err)
	}
	if available != 2 || count != 1 || checked != 0 {
		t.Fatal("failed transaction left partial state")
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox DROP CONSTRAINT force_failure`); err != nil {
		t.Fatal(err)
	}
	f.must(t, c)
	_, err := f.repo.Execute(context.Background(), uuid.New(), f.actor, c, nil)
	var app *apperrors.AppError
	if !errors.As(err, &app) || app.HTTPStatus != 404 {
		t.Fatalf("cross-tenant access: %v", err)
	}
}

func TestRentalAllocationWindowsAndOverdue(t *testing.T) {
	f := rentalTest(t, 1)
	now := time.Now().UTC()
	pastStart, pastEnd := now.Add(-48*time.Hour), now.Add(-24*time.Hour)
	first := f.command(rental.Allocate, 1)
	first.StartsAt = &pastStart
	first.EndsAt = &pastEnd
	f.must(t, first)
	f.must(t, f.command(rental.Checkout, 1))
	project2 := uuid.New()
	next := f.command(rental.Allocate, 1)
	next.ProjectID = &project2
	start, end := now.Add(time.Hour), now.Add(2*time.Hour)
	next.StartsAt = &start
	next.EndsAt = &end
	_, err := f.execute(next)
	requireConflict(t, err)
	back := f.command(rental.Checkin, 1)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	f.must(t, next)
	project3 := uuid.New()
	later := f.command(rental.Allocate, 1)
	later.ProjectID = &project3
	later.StartsAt = &end
	endLater := end.Add(time.Hour)
	later.EndsAt = &endLater
	f.must(t, later)
	project4 := uuid.New()
	overlap := f.command(rental.Allocate, 1)
	overlap.ProjectID = &project4
	overlap.StartsAt = &start
	overlap.EndsAt = &endLater
	_, err = f.execute(overlap)
	requireConflict(t, err)
}

func TestRentalGuardsGenericEquipmentEdits(t *testing.T) {
	f := rentalTest(t, 3)
	repo := NewEquipmentRepo(f.pool)
	stale, err := repo.GetByID(context.Background(), f.equipment, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	f.must(t, f.command(rental.Allocate, 3))
	f.must(t, f.command(rental.Checkout, 1))
	stale.Name = "stale mutation"
	requireConflict(t, repo.Update(context.Background(), stale))
	requireConflict(t, repo.UpdateStatus(context.Background(), f.equipment, f.tenant, "damaged"))
	requireConflict(t, repo.UpdateCondition(context.Background(), f.equipment, f.tenant, "damaged"))
	requireConflict(t, repo.Deactivate(context.Background(), f.equipment, f.tenant))
	fresh, err := repo.GetByID(context.Background(), f.equipment, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	fresh.QuantityTotal = 2
	requireConflict(t, repo.Update(context.Background(), fresh))
	fresh, err = repo.GetByID(context.Background(), f.equipment, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	fresh.QuantityTotal = 4
	fresh.QuantityAvailable = 999
	requireConflict(t, repo.Update(context.Background(), fresh))
	fresh, err = repo.GetByID(context.Background(), f.equipment, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Name = "safe metadata"
	fresh.QuantityAvailable = 999
	if err := repo.Update(context.Background(), fresh); err != nil {
		t.Fatal(err)
	}
	if fresh.QuantityAvailable != 2 {
		t.Fatal("metadata edit changed stock")
	}
}

func TestRentalAmbiguousAndBlockedCases(t *testing.T) {
	f := rentalTest(t, 2)
	f.must(t, f.command(rental.Allocate, 1))
	f.must(t, f.command(rental.Checkout, 1))
	second := uuid.New()
	allocate := f.command(rental.Allocate, 1)
	allocate.ProjectID = &second
	f.must(t, allocate)
	checkout := f.command(rental.Checkout, 1)
	checkout.ProjectID = &second
	f.must(t, checkout)
	back := f.command(rental.Checkin, 1)
	back.ProjectID = nil
	back.Disposition = rental.Serviceable
	_, err := f.execute(back)
	requireConflict(t, err)
	if _, err = f.pool.Exec(context.Background(), `UPDATE equipment SET is_active=false WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	blocked := f.command(rental.Allocate, 2)
	_, err = f.execute(blocked)
	requireConflict(t, err)
}

func TestRentalRechecksProjectButPreservesAcceptedReplay(t *testing.T) {
	f := rentalTest(t, 2)
	allocate := f.command(rental.Allocate, 2)
	f.must(t, allocate)
	closed := func(context.Context, string, uuid.UUID) error { return conflict("project closed") }
	_, err := f.repo.Execute(context.Background(), f.tenant, f.actor, f.command(rental.Checkout, 1), closed)
	requireConflict(t, err)
	_, err = f.repo.Execute(context.Background(), f.tenant, f.actor, f.command(rental.Allocate, 2), closed)
	requireConflict(t, err)
	if _, err = f.repo.Execute(context.Background(), f.tenant, f.actor, allocate, closed); err != nil {
		t.Fatalf("accepted replay must survive project closure: %v", err)
	}
	var available int
	if err := f.pool.QueryRow(context.Background(), `SELECT quantity_available FROM equipment WHERE id=$1`, f.equipment).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if available != 2 {
		t.Fatal("failed project verification changed stock")
	}
}

func TestRentalEarlyCheckoutPreservesExistingCommitment(t *testing.T) {
	f := rentalTest(t, 1)
	now := time.Now().UTC()
	startA, endA, endB := now.Add(-time.Hour), now.Add(24*time.Hour), now.Add(48*time.Hour)
	a := f.command(rental.Allocate, 1)
	a.StartsAt = &startA
	a.EndsAt = &endA
	f.must(t, a)
	projectB := uuid.New()
	b := f.command(rental.Allocate, 1)
	b.ProjectID = &projectB
	b.StartsAt = &endA
	b.EndsAt = &endB
	f.must(t, b)
	early := f.command(rental.Checkout, 1)
	early.ProjectID = &projectB
	_, err := f.execute(early)
	requireConflict(t, err)
	var available, moves int
	if err := f.pool.QueryRow(context.Background(), `SELECT quantity_available,(SELECT SUM(checked_out) FROM rental_allocations) FROM equipment WHERE id=$1`, f.equipment).Scan(&available, &moves); err != nil {
		t.Fatal(err)
	}
	if available != 1 || moves != 0 {
		t.Fatal("rejected early checkout changed stock")
	}
	ordinary := f.must(t, f.command(rental.Checkout, 1))
	if ordinary.QuantityAvailable != 0 || ordinary.Allocation.Outstanding != 1 {
		t.Fatalf("ordinary checkout failed: %+v", ordinary)
	}
}

func TestRentalPermittedEarlyCheckoutPersistsCoverage(t *testing.T) {
	f := rentalTest(t, 1)
	now := time.Now().UTC()
	futureStart, futureEnd := now.Add(24*time.Hour), now.Add(48*time.Hour)
	a := f.command(rental.Allocate, 1)
	a.StartsAt = &futureStart
	a.EndsAt = &futureEnd
	f.must(t, a)
	checkout := f.command(rental.Checkout, 1)
	result := f.must(t, checkout)
	if result.Allocation.StartsAt == nil || result.Allocation.StartsAt.Before(now) || !result.Allocation.StartsAt.Before(futureStart) {
		t.Fatalf("actual custody start missing: %+v", result.Allocation)
	}
	var persistedStart time.Time
	var count int
	if err := f.pool.QueryRow(context.Background(), `SELECT starts_at,(SELECT COUNT(*) FROM rental_allocations) FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2`, f.tenant, f.project).Scan(&persistedStart, &count); err != nil {
		t.Fatal(err)
	}
	if count != 1 || !persistedStart.Before(futureStart) {
		t.Fatal("checkout must expand existing plan, not add another commitment")
	}
	projectB := uuid.New()
	b := f.command(rental.Allocate, 1)
	b.ProjectID = &projectB
	startB, endB := now.Add(time.Hour), now.Add(2*time.Hour)
	b.StartsAt = &startB
	b.EndsAt = &endB
	_, err := f.execute(b)
	requireConflict(t, err)
	retry := f.must(t, checkout)
	if retry.QuantityAvailable != 0 || retry.Allocation.CheckedOut != 1 {
		t.Fatal("early checkout retry moved stock twice")
	}
	back := f.command(rental.Checkin, 1)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	f.must(t, b)
}
