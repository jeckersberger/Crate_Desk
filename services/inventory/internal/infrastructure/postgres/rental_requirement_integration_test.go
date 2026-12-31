package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func (f *rentalFixture) requirement(kind, status string, qty int) rental.RequirementCommand {
	now := time.Now().UTC()
	return rental.RequirementCommand{OperationID: uuid.New(), RequirementID: uuid.New(), ProjectID: f.project, EquipmentID: f.equipment, Kind: kind, Quantity: qty, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(24 * time.Hour), Status: status}
}
func (f *rentalFixture) executeRequirement(c rental.RequirementCommand) (*rental.RequirementResult, error) {
	return f.repo.ExecuteRequirement(context.Background(), f.tenant, f.actor, c, func(context.Context, string, uuid.UUID) error { return nil })
}
func (f *rentalFixture) mustRequirement(t *testing.T, c rental.RequirementCommand) *rental.RequirementResult {
	t.Helper()
	result, err := f.executeRequirement(c)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestRentalRequirementsHaveIndependentAdditiveCapacity(t *testing.T) {
	f := rentalTest(t, 3)
	a := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 2)
	first := f.mustRequirement(t, a)
	b := f.requirement(rental.RequirementPacklist, rental.RequirementConfirmed, 2)
	_, err := f.executeRequirement(b)
	requireConflict(t, err)
	b.Quantity = 1
	second := f.mustRequirement(t, b)
	if first.Requirement.AllocationID == nil || second.Requirement.AllocationID == nil || *first.Requirement.AllocationID == *second.Requirement.AllocationID {
		t.Fatal("source allocations were merged")
	}
	rows, err := f.repo.List(context.Background(), f.tenant, f.project, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected distinct allocations, got %d", len(rows))
	}
	for _, row := range rows {
		if row.RequirementID == nil || row.SourceKind == "manual" {
			t.Fatal("source identity missing")
		}
	}
	_, err = f.execute(f.command(rental.Allocate, 1))
	requireConflict(t, err)
}

func TestRentalRequirementsConcurrentConfirmationSerializesCapacity(t *testing.T) {
	f := rentalTest(t, 1)
	a := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 1)
	b := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 1)
	b.ProjectID = uuid.New()
	start := make(chan struct{})
	out := make(chan error, 2)
	var wg sync.WaitGroup
	for _, c := range []rental.RequirementCommand{a, b} {
		wg.Add(1)
		go func(command rental.RequirementCommand) {
			defer wg.Done()
			<-start
			_, err := f.executeRequirement(command)
			out <- err
		}(c)
	}
	close(start)
	wg.Wait()
	close(out)
	successes := 0
	for err := range out {
		if err == nil {
			successes++
		} else {
			requireConflict(t, err)
		}
	}
	if successes != 1 {
		t.Fatalf("expected one confirmation, got %d", successes)
	}
}

func TestRentalRequirementsRespectIndependentWindows(t *testing.T) {
	f := rentalTest(t, 1)
	a := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 1)
	// Exercise a real sub-microsecond input instead of depending on clock precision.
	a.StartsAt = a.StartsAt.Truncate(time.Second).Add(123456789 * time.Nanosecond)
	a.EndsAt = a.StartsAt.Add(24 * time.Hour)
	f.mustRequirement(t, a)
	b := f.requirement(rental.RequirementPacklist, rental.RequirementConfirmed, 1)
	b.StartsAt = a.EndsAt
	b.EndsAt = b.StartsAt.Add(24 * time.Hour)
	f.mustRequirement(t, b)
	before, err := f.repo.ListRequirements(context.Background(), f.tenant, &f.project, nil)
	if err != nil {
		t.Fatal(err)
	}
	beforeAllocations, err := f.repo.List(context.Background(), f.tenant, f.project, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 2 || len(beforeAllocations) != 2 {
		t.Fatal("accepted requirements did not create two distinct lines")
	}
	for _, row := range before {
		if row.ID == b.RequirementID && (!row.StartsAt.Equal(b.StartsAt.Truncate(time.Microsecond)) || !row.EndsAt.Equal(b.EndsAt.Truncate(time.Microsecond)) || row.Revision != 1) {
			t.Fatalf("accepted interval was not persisted at PostgreSQL precision: %+v", row)
		}
	}
	b.OperationID = uuid.New()
	b.ExpectedRevision = 1
	b.StartsAt = a.StartsAt
	_, err = f.executeRequirement(b)
	requireConflict(t, err)
	rows, err := f.repo.ListRequirements(context.Background(), f.tenant, &f.project, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Compare the exact durable states before and after rejection. Comparing a
	// database read with the original nanosecond request creates false failures.
	beforeJSON, _ := json.Marshal(before)
	afterJSON, _ := json.Marshal(rows)
	if string(beforeJSON) != string(afterJSON) {
		t.Fatalf("rejected edit changed persisted requirements: before=%s after=%s", beforeJSON, afterJSON)
	}
	afterAllocations, err := f.repo.List(context.Background(), f.tenant, f.project, true)
	if err != nil {
		t.Fatal(err)
	}
	beforeJSON, _ = json.Marshal(beforeAllocations)
	afterJSON, _ = json.Marshal(afterAllocations)
	if string(beforeJSON) != string(afterJSON) {
		t.Fatalf("rejected edit changed persisted allocations: before=%s after=%s", beforeJSON, afterJSON)
	}
}

func TestRentalRequirementTimestampUsesPostgresMicrosecondPrecision(t *testing.T) {
	original := time.Date(2026, 9, 19, 10, 0, 0, 123456789, time.UTC)
	codec := pgtype.NewMap()
	encoded, err := codec.Encode(pgtype.TimestamptzOID, pgtype.BinaryFormatCode, original, nil)
	if err != nil {
		t.Fatal(err)
	}
	var restored time.Time
	if err := codec.Scan(pgtype.TimestamptzOID, pgtype.BinaryFormatCode, encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Equal(original) || !restored.Equal(original.Truncate(time.Microsecond)) {
		t.Fatalf("unexpected pgx timestamp precision: original=%s restored=%s", original.Format(time.RFC3339Nano), restored.Format(time.RFC3339Nano))
	}
}

func TestRentalPendingDemandCanExceedStockAndBlocksProjectClose(t *testing.T) {
	f := rentalTest(t, 1)
	pending := f.requirement(rental.RequirementPacklist, rental.RequirementPending, 25)
	r := f.mustRequirement(t, pending)
	if r.Requirement.AllocationID != nil {
		t.Fatal("pending demand consumed allocation")
	}
	manual := f.must(t, f.command(rental.Allocate, 1))
	if manual.QuantityAvailable != 1 {
		t.Fatal("pending consumed physical stock")
	}
	f.must(t, f.command(rental.Release, 0))
	_, err := f.executeProject(f.projectCommand(rental.CloseProject))
	requireConflict(t, err)
	confirm := pending
	confirm.OperationID = uuid.New()
	confirm.ExpectedRevision = 1
	confirm.Status = rental.RequirementConfirmed
	_, err = f.executeRequirement(confirm)
	requireConflict(t, err)
	cancel := pending
	cancel.OperationID = uuid.New()
	cancel.ExpectedRevision = 1
	cancel.Status = rental.RequirementCancelled
	r = f.mustRequirement(t, cancel)
	if r.Requirement.Quantity != 25 || r.Requirement.Status != rental.RequirementCancelled {
		t.Fatal("cancellation lost original demand")
	}
	if _, err := f.executeProject(f.projectCommand(rental.CloseProject)); err != nil {
		t.Fatal(err)
	}
	other := f.requirement(rental.RequirementReservation, rental.RequirementPending, 1)
	_, err = f.executeRequirement(other)
	requireConflict(t, err)
}

func TestRentalRequirementRevisionAndReplay(t *testing.T) {
	f := rentalTest(t, 3)
	command := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 1)
	original := f.mustRequirement(t, command)
	replay, err := f.repo.ExecuteRequirement(context.Background(), f.tenant, uuid.New(), command, func(context.Context, string, uuid.UUID) error { return apperrors.ErrNotFound })
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(original)
	b, _ := json.Marshal(replay)
	if string(a) != string(b) {
		t.Fatal("accepted requirement replay changed result")
	}
	changed := command
	changed.Quantity = 2
	_, err = f.executeRequirement(changed)
	requireConflict(t, err)
	changed.OperationID = uuid.New()
	_, err = f.executeRequirement(changed)
	requireConflict(t, err)
	changed.ExpectedRevision = 1
	current := f.mustRequirement(t, changed)
	if current.Requirement.Revision != 2 || *current.Requirement.AllocationID != *original.Requirement.AllocationID {
		t.Fatal("edit lost source allocation identity")
	}
	_, err = f.executeRequirement(command)
	requireConflict(t, err)
}

func TestRentalRequirementRejectsIdentityAndTenantChanges(t *testing.T) {
	f := rentalTest(t, 2)
	c := f.requirement(rental.RequirementReservation, rental.RequirementPending, 1)
	f.mustRequirement(t, c)
	changed := c
	changed.OperationID = uuid.New()
	changed.ExpectedRevision = 1
	changed.Kind = rental.RequirementPacklist
	_, err := f.executeRequirement(changed)
	requireConflict(t, err)
	changed = c
	changed.OperationID = uuid.New()
	changed.ExpectedRevision = 1
	changed.ProjectID = uuid.New()
	_, err = f.executeRequirement(changed)
	requireConflict(t, err)
	_, err = f.repo.ExecuteRequirement(context.Background(), uuid.New(), f.actor, c, func(context.Context, string, uuid.UUID) error { return nil })
	var app *apperrors.AppError
	if !errors.As(err, &app) || app.HTTPStatus != 404 {
		t.Fatalf("foreign tenant accessed requirement: %v", err)
	}
	rows, err := f.repo.ListRequirements(context.Background(), uuid.New(), nil, nil)
	if err != nil || len(rows) != 0 {
		t.Fatal("requirement listing leaked tenant state")
	}
}

func TestRentalRequirementOutboxFailureRollsBackAllState(t *testing.T) {
	f := rentalTest(t, 2)
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox ADD CONSTRAINT fail_requirement CHECK(event_type<>'rental.requirement')`); err != nil {
		t.Fatal(err)
	}
	c := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 1)
	if _, err := f.executeRequirement(c); err == nil {
		t.Fatal("expected atomic failure")
	}
	var reqs, allocs, ops, history int
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT COUNT(*) FROM rental_requirements),(SELECT COUNT(*) FROM rental_allocations),(SELECT COUNT(*) FROM rental_operations),(SELECT COUNT(*) FROM equipment_history)`).Scan(&reqs, &allocs, &ops, &history); err != nil {
		t.Fatal(err)
	}
	if reqs+allocs+ops+history != 0 {
		t.Fatalf("partial requirement persisted: %d %d %d %d", reqs, allocs, ops, history)
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox DROP CONSTRAINT fail_requirement`); err != nil {
		t.Fatal(err)
	}
	f.mustRequirement(t, c)
}

func TestRentalRequirementCancellationAndManualIsolation(t *testing.T) {
	f := rentalTest(t, 3)
	c := f.requirement(rental.RequirementReservation, rental.RequirementConfirmed, 2)
	r := f.mustRequirement(t, c)
	allocationID := r.Requirement.AllocationID
	f.must(t, f.command(rental.Allocate, 1))
	f.must(t, f.command(rental.Release, 0))
	release := f.command(rental.Release, 0)
	release.AllocationID = allocationID
	_, err := f.execute(release)
	requireConflict(t, err)
	allocate := f.command(rental.Allocate, 1)
	allocate.AllocationID = allocationID
	_, err = f.execute(allocate)
	requireConflict(t, err)
	checkout := f.command(rental.Checkout, 2)
	checkout.AllocationID = allocationID
	f.must(t, checkout)
	cancel := c
	cancel.OperationID = uuid.New()
	cancel.ExpectedRevision = 1
	cancel.Status = rental.RequirementCancelled
	_, err = f.executeRequirement(cancel)
	requireConflict(t, err)
	pending := cancel
	pending.OperationID = uuid.New()
	pending.Status = rental.RequirementPending
	_, err = f.executeRequirement(pending)
	requireConflict(t, err)
	back := f.command(rental.Checkin, 2)
	back.AllocationID = allocationID
	back.Disposition = rental.Serviceable
	f.must(t, back)
	returned := f.mustRequirement(t, pending)
	if returned.Requirement.AllocationID == nil || *returned.Requirement.AllocationID != *allocationID {
		t.Fatal("unconfirmation lost allocation history")
	}
	cancel.ExpectedRevision = 2
	f.mustRequirement(t, cancel)
	var checked, returnedCount int
	var status string
	if err := f.pool.QueryRow(context.Background(), `SELECT checked_out,returned,status FROM rental_allocations WHERE id=$1`, allocationID).Scan(&checked, &returnedCount, &status); err != nil {
		t.Fatal(err)
	}
	if checked != 2 || returnedCount != 2 || status != "released" {
		t.Fatal("cancellation reset fulfillment history")
	}
}
