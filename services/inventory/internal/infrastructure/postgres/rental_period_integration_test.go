package postgres

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func berlinTime(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", value, rental.Berlin)
	if err != nil {
		t.Fatal(err)
	}
	return at.UTC()
}

func allowed(context.Context, string, uuid.UUID) error { return nil }

func (f *rentalFixture) reserveFor(t *testing.T, project uuid.UUID, from, to time.Time, quantity int, status string) rental.Requirement {
	t.Helper()
	result, err := f.repo.ExecuteRequirement(context.Background(), f.tenant, f.actor, rental.RequirementCommand{
		OperationID: uuid.New(), RequirementID: uuid.New(), ProjectID: project, EquipmentID: f.equipment,
		Kind: rental.RequirementReservation, Quantity: quantity, StartsAt: from, EndsAt: to, Status: status,
	}, allowed)
	if err != nil {
		t.Fatal(err)
	}
	return result.Requirement
}

func (f *rentalFixture) shift(t *testing.T, project uuid.UUID, from, until, start, end time.Time) *rental.PeriodResult {
	t.Helper()
	result, err := f.repo.ExecutePeriod(context.Background(), f.tenant, f.actor, rental.PeriodCommand{OperationID: uuid.New(), ProjectID: project,
		Moves: []rental.PeriodMove{{From: &from, Until: &until, StartsAt: start, EndsAt: end}}}, allowed)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func (f *rentalFixture) times(t *testing.T, requirement uuid.UUID) (start, end time.Time) {
	t.Helper()
	var from, until time.Time
	err := f.pool.QueryRow(context.Background(), `SELECT r.starts_at,r.ends_at,COALESCE(a.starts_at,r.starts_at),COALESCE(a.ends_at,r.ends_at) FROM rental_requirements r LEFT JOIN rental_allocations a ON a.id=r.allocation_id WHERE r.id=$1`, requirement).Scan(&start, &end, &from, &until)
	if err != nil || !from.Equal(start) || !until.Equal(end) {
		t.Fatalf("demand %v-%v and booking %v-%v differ (%v)", start, end, from, until, err)
	}
	return
}

func TestSameDayChangeFromReservationToReturn(t *testing.T) {
	f := rentalTest(t, 1)
	f.buffered(t, 1)
	now := time.Now().UTC().Truncate(time.Minute)
	first, second := uuid.New(), uuid.New()
	f.reserveFor(t, first, now.Add(-2*time.Hour), now.Add(2*time.Hour), 1, rental.RequirementConfirmed)
	// Two hours later including one hour of preparation is free, a minute less is not.
	requireConflict(t, f.reserve(now.Add(3*time.Hour-time.Minute), now.Add(6*time.Hour), 1))
	f.reserveFor(t, second, now.Add(3*time.Hour), now.Add(6*time.Hour), 1, rental.RequirementConfirmed)

	issue := func(project uuid.UUID, action string) rental.Command {
		c := f.command(action, 1)
		c.ProjectID = &project
		c.SourceUnassigned = false
		if action == rental.Checkin {
			c.Disposition = rental.Serviceable
		}
		return c
	}
	f.must(t, issue(first, rental.Checkout))
	if _, err := f.execute(issue(second, rental.Checkout)); err == nil {
		t.Fatal("the device was handed out twice")
	}
	f.must(t, issue(first, rental.Checkin))
	f.must(t, issue(second, rental.Checkout))
	f.must(t, issue(second, rental.Checkin))
}

func TestConcurrentReservationsOfTheLastPiece(t *testing.T) {
	f := rentalTest(t, 1)
	noon := berlinTime(t, "2031-06-10 12:00")
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Go(func() { errs <- f.reserve(noon.Add(time.Duration(i)*time.Minute), noon.Add(2*time.Hour), 1) })
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
			continue
		}
		requireConflict(t, err)
	}
	if accepted != 1 {
		t.Fatalf("%d reservations of one device accepted", accepted)
	}
	if err := f.reserve(noon.Add(2*time.Hour), noon.Add(3*time.Hour), 1); err != nil {
		t.Fatalf("the end belongs to the next booking: %v", err)
	}
}

func TestBufferOverClockChangeKeepsWholeDays(t *testing.T) {
	f := rentalTest(t, 1)
	f.buffered(t, 24)
	// The clocks change in the night to 30 March 2031.
	if err := f.reserve(berlinTime(t, "2031-03-28 00:00"), berlinTime(t, "2031-03-30 00:00"), 1); err != nil {
		t.Fatal(err)
	}
	if err := f.reserve(berlinTime(t, "2031-03-31 00:00"), berlinTime(t, "2031-04-01 00:00"), 1); err != nil {
		t.Fatalf("one day of preparation is over at midnight: %v", err)
	}
}

func TestPeriodMovesAllMaterialOrNothing(t *testing.T) {
	f := rentalTest(t, 2)
	from, until := berlinTime(t, "2031-06-10 00:00"), berlinTime(t, "2031-06-12 00:00")
	project, other := uuid.New(), uuid.New()
	booked := f.reserveFor(t, project, from, until, 1, rental.RequirementConfirmed)
	open := f.reserveFor(t, project, from, until, 5, rental.RequirementPending)
	own := f.reserveFor(t, project, from.Add(time.Hour), until, 1, rental.RequirementConfirmed)
	f.reserveFor(t, other, berlinTime(t, "2031-06-12 14:00"), berlinTime(t, "2031-06-13 00:00"), 2, rental.RequirementConfirmed)

	blocked := f.shift(t, project, from, until, from, berlinTime(t, "2031-06-12 14:01"))
	if blocked.Accepted || len(blocked.Conflicts) != 1 {
		t.Fatalf("one minute too long was accepted: %+v", blocked)
	}
	found := blocked.Conflicts[0]
	if found.EquipmentID != f.equipment || found.EquipmentName != "Rental test" || found.Missing != 1 || len(found.Bookings) != 1 || found.Bookings[0].ProjectID != other ||
		!found.From.Equal(berlinTime(t, "2031-06-12 14:00")) || !found.Until.Equal(berlinTime(t, "2031-06-12 14:01")) {
		t.Fatalf("conflict: %+v", found)
	}
	if start, end := f.times(t, booked.ID); !start.Equal(from) || !end.Equal(until) {
		t.Fatal("a rejected change moved material")
	}

	end := berlinTime(t, "2031-06-12 14:00")
	command := rental.PeriodCommand{OperationID: uuid.New(), ProjectID: project, Moves: []rental.PeriodMove{{From: &from, Until: &until, StartsAt: from, EndsAt: end}}}
	moved, err := f.repo.ExecutePeriod(context.Background(), f.tenant, f.actor, command, allowed)
	if err != nil || !moved.Accepted || moved.Moved != 2 || moved.Kept != 1 || len(moved.Requirements) != 2 {
		t.Fatalf("moved: %+v %v", moved, err)
	}
	for _, id := range []uuid.UUID{booked.ID, open.ID} {
		if _, got := f.times(t, id); !got.Equal(end) {
			t.Fatalf("%v ends %v", id, got)
		}
	}
	if start, _ := f.times(t, own.ID); !start.Equal(from.Add(time.Hour)) {
		t.Fatal("material with its own period was moved")
	}
	if again, err := f.repo.ExecutePeriod(context.Background(), f.tenant, f.actor, command, allowed); err != nil || again.Moved != 2 || again.Requirements[0].Revision != 2 {
		t.Fatalf("retry: %+v %v", again, err)
	}
	// Another tenant finds nothing to move.
	foreign, err := f.repo.ExecutePeriod(context.Background(), uuid.New(), f.actor, rental.PeriodCommand{OperationID: uuid.New(), ProjectID: project, Moves: []rental.PeriodMove{{From: &from, Until: &end, StartsAt: from, EndsAt: until}}}, allowed)
	if err != nil || foreign.Moved != 0 || foreign.Kept != 0 {
		t.Fatalf("foreign tenant: %+v %v", foreign, err)
	}
	if late, err := f.repo.LateReturns(context.Background(), uuid.New(), project); err != nil || len(late) != 0 {
		t.Fatalf("foreign tenant sees %+v %v", late, err)
	}
}

func TestPeriodShrinksEvenWhenOverbooked(t *testing.T) {
	f := rentalTest(t, 2)
	from, until := berlinTime(t, "2031-06-10 00:00"), berlinTime(t, "2031-06-12 00:00")
	project := uuid.New()
	f.reserveFor(t, project, from, until, 2, rental.RequirementConfirmed)
	f.mustStock(t, f.reconcile(t, 1, 1, 0))
	if result := f.shift(t, project, from, until, from, until.Add(-time.Hour)); !result.Accepted || result.Moved != 1 {
		t.Fatalf("shorter period: %+v", result)
	}
	if result := f.shift(t, project, from, until.Add(-time.Hour), from, until); result.Accepted || result.Conflicts[0].Missing != 1 || len(result.Conflicts[0].Bookings) != 0 {
		t.Fatalf("longer period: %+v", result)
	}
}

func TestPeriodKeepsTheMomentMaterialLeft(t *testing.T) {
	f := rentalTest(t, 1)
	now := time.Now().UTC().Truncate(time.Minute)
	from, until := now.Add(24*time.Hour), now.Add(48*time.Hour)
	booked := f.reserveFor(t, f.project, from, until, 1, rental.RequirementConfirmed)
	f.must(t, f.command(rental.Checkout, 1))
	if result := f.shift(t, f.project, from, until, from.Add(time.Hour), until.Add(time.Hour)); !result.Accepted || result.Moved != 1 || result.Kept != 0 {
		t.Fatalf("moved: %+v", result)
	}
	var start, end time.Time
	if err := f.pool.QueryRow(context.Background(), `SELECT starts_at,ends_at FROM rental_allocations WHERE requirement_id=$1`, booked.ID).Scan(&start, &end); err != nil {
		t.Fatal(err)
	}
	if start.After(time.Now()) || !end.Equal(until.Add(time.Hour)) {
		t.Fatalf("issued material is planned from %v to %v", start, end)
	}
}

func TestOverdueMaterialWarnsTheNextProject(t *testing.T) {
	f := rentalTest(t, 1)
	now := time.Now().UTC().Truncate(time.Minute)
	next := uuid.New()
	f.reserveFor(t, f.project, now.Add(-4*time.Hour), now.Add(time.Hour), 1, rental.RequirementConfirmed)
	f.reserveFor(t, next, now.Add(2*time.Hour), now.Add(5*time.Hour), 1, rental.RequirementConfirmed)
	f.must(t, f.command(rental.Checkout, 1))
	late := func(project uuid.UUID) []rental.LateReturn {
		t.Helper()
		items, err := f.repo.LateReturns(context.Background(), f.tenant, project)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	if items := late(next); len(items) != 0 {
		t.Fatalf("not overdue yet: %+v", items)
	}
	due := now.Add(-time.Hour)
	f.exec(t, `UPDATE rental_allocations SET ends_at=$2 WHERE project_id=$1`, f.project, due)
	items := late(next)
	if len(items) != 1 || items[0].ProjectID != f.project || !items[0].DueAt.Equal(due) || !items[0].NeededAt.Equal(now.Add(2*time.Hour)) || items[0].Quantity != 1 {
		t.Fatalf("missing warning: %+v", items)
	}
	if items := late(f.project); len(items) != 0 {
		t.Fatalf("the late project warns about itself: %+v", items)
	}
	overdue, err := f.repo.OutstandingRentals(context.Background(), f.tenant)
	if err != nil || len(overdue) != 1 {
		t.Fatalf("overdue report: %+v %v", overdue, err)
	}
	c := f.command(rental.Checkin, 1)
	c.Disposition = rental.Serviceable
	f.must(t, c)
	if items := late(next); len(items) != 0 {
		t.Fatalf("warning stays after the return: %+v", items)
	}
}

// Whole days written before migration 027 keep their calendar days.
func TestMigrationMovesWholeDaysToBerlin(t *testing.T) {
	f := rentalTest(t, 1) // provides the schema, which is emptied and filled again
	ctx := context.Background()
	var schema string
	if err := f.pool.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `DROP SCHEMA `+schema+` CASCADE`)
	f.exec(t, `CREATE SCHEMA `+schema)
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	dir := t.TempDir()
	files, _ := filepath.Glob(filepath.Join("..", "..", "..", "migrations", "*.sql"))
	copyFiles := func(older bool) {
		for _, file := range files {
			name := filepath.Base(file)
			if strings.HasSuffix(name, ".down.sql") || (name < "027") != older {
				continue
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	copyFiles(true)
	if err := database.RunMigrations(ctx, pool, dir); err != nil {
		t.Fatal(err)
	}
	equipment, tenant := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'Alt','available','operational',9,9,true)`, equipment, tenant); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, from, until, start, end string }{
		{"summer", "2026-07-01T00:00:00Z", "2026-07-04T00:00:00Z", "2026-06-30T22:00:00Z", "2026-07-03T22:00:00Z"},
		{"winter", "2026-01-10T00:00:00Z", "2026-01-11T00:00:00Z", "2026-01-09T23:00:00Z", "2026-01-10T23:00:00Z"},
		{"clock change", "2026-03-28T00:00:00Z", "2026-03-30T00:00:00Z", "2026-03-27T23:00:00Z", "2026-03-29T22:00:00Z"},
		{"issued early", "2026-07-01T09:13:27Z", "2026-07-04T00:00:00Z", "2026-07-01T09:13:27Z", "2026-07-03T22:00:00Z"},
		{"issued shortly before the end", "2026-07-03T23:00:00Z", "2026-07-04T00:00:00Z", "2026-07-03T23:00:00Z", "2026-07-04T00:00:00Z"},
		{"without a period", "", "", "", ""},
	}
	ids := map[string]uuid.UUID{}
	null := func(value string) any {
		if value == "" {
			return nil
		}
		return value
	}
	for _, c := range cases {
		id := uuid.New()
		ids[c.name] = id
		if _, err := pool.Exec(ctx, `INSERT INTO rental_allocations(id,tenant_id,project_id,equipment_id,quantity,starts_at,ends_at,status) VALUES($1,$2,$3,$4,1,$5::timestamptz,$6::timestamptz,'planned')`, id, tenant, uuid.New(), equipment, null(c.from), null(c.until)); err != nil {
			t.Fatal(err)
		}
		if c.from == "" {
			continue
		}
		if _, err := pool.Exec(ctx, `INSERT INTO rental_requirements(tenant_id,id,project_id,equipment_id,kind,quantity,starts_at,ends_at,status,revision) VALUES($1,$2,$3,$4,'reservation',1,$5::timestamptz,$6::timestamptz,'pending',1)`, tenant, id, uuid.New(), equipment, c.from, c.until); err != nil {
			t.Fatal(err)
		}
	}
	copyFiles(false)
	if err := database.RunMigrations(ctx, pool, dir); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"rental_allocations", "rental_requirements"} {
		for _, c := range cases {
			if c.from == "" && table == "rental_requirements" {
				continue
			}
			var start, end *time.Time
			if err := pool.QueryRow(ctx, `SELECT starts_at,ends_at FROM `+table+` WHERE id=$1`, ids[c.name]).Scan(&start, &end); err != nil {
				t.Fatal(err)
			}
			for i, got := range []*time.Time{start, end} {
				want := []string{c.start, c.end}[i]
				if (got == nil) != (want == "") || got != nil && got.UTC().Format(time.RFC3339) != want {
					t.Errorf("%s, %s: %v, wanted %s", table, c.name, got, want)
				}
			}
		}
	}
}
