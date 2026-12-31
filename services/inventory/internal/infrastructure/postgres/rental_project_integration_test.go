package postgres

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func (f *rentalFixture) projectCommand(action string) rental.ProjectCommand {
	return rental.ProjectCommand{OperationID: uuid.New(), ProjectID: f.project, Action: action}
}
func (f *rentalFixture) executeProject(c rental.ProjectCommand) (*rental.ProjectResult, error) {
	return f.repo.ExecuteProject(context.Background(), f.tenant, f.actor, c, func(context.Context, string, uuid.UUID) error { return nil })
}
func waitRentalError(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(15 * time.Second):
		t.Fatal("rental transaction did not finish")
		return nil
	}
}

func TestRentalProjectCloseBlocksNewAllocation(t *testing.T) {
	f := rentalTest(t, 2)
	verified, finish := make(chan struct{}), make(chan struct{})
	closed, allocated := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := f.repo.ExecuteProject(context.Background(), f.tenant, f.actor, f.projectCommand(rental.CloseProject), func(context.Context, string, uuid.UUID) error { close(verified); <-finish; return nil })
		closed <- err
	}()
	<-verified
	go func() { _, err := f.execute(f.command(rental.Allocate, 1)); allocated <- err }()
	close(finish)
	if err := waitRentalError(t, closed); err != nil {
		t.Fatal(err)
	}
	requireConflict(t, waitRentalError(t, allocated))
	var rows int
	if err := f.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM rental_allocations`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatal("closed project gained allocation")
	}
}

func TestRentalProjectAllocationWinsAgainstClose(t *testing.T) {
	f := rentalTest(t, 2)
	verified, finish := make(chan struct{}), make(chan struct{})
	closed, allocated := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := f.repo.Execute(context.Background(), f.tenant, f.actor, f.command(rental.Allocate, 1), func(context.Context, string, uuid.UUID) error { close(verified); <-finish; return nil })
		allocated <- err
	}()
	<-verified
	go func() { _, err := f.executeProject(f.projectCommand(rental.CloseProject)); closed <- err }()
	close(finish)
	if err := waitRentalError(t, allocated); err != nil {
		t.Fatal(err)
	}
	requireConflict(t, waitRentalError(t, closed))
	var state string
	if err := f.pool.QueryRow(context.Background(), `SELECT state FROM rental_project_gates WHERE tenant_id=$1 AND project_id=$2`, f.tenant, f.project).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "open" {
		t.Fatal("commitment was closed")
	}
}

func TestRentalProjectCloseAndCheckoutSerialize(t *testing.T) {
	f := rentalTest(t, 1)
	f.must(t, f.command(rental.Allocate, 1))
	verified, finish := make(chan struct{}), make(chan struct{})
	closed, moved := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := f.repo.ExecuteProject(context.Background(), f.tenant, f.actor, f.projectCommand(rental.CloseProject), func(context.Context, string, uuid.UUID) error { close(verified); <-finish; return nil })
		closed <- err
	}()
	<-verified
	go func() { _, err := f.execute(f.command(rental.Checkout, 1)); moved <- err }()
	close(finish)
	requireConflict(t, waitRentalError(t, closed))
	if err := waitRentalError(t, moved); err != nil {
		t.Fatal(err)
	}
	_, err := f.executeProject(f.projectCommand(rental.CloseProject))
	requireConflict(t, err)
}

func TestRentalProjectReturnCanCompleteDuringClose(t *testing.T) {
	f := rentalTest(t, 1)
	f.must(t, f.command(rental.Allocate, 1))
	f.must(t, f.command(rental.Checkout, 1))
	verified, finish := make(chan struct{}), make(chan struct{})
	closed := make(chan error, 1)
	go func() {
		_, err := f.repo.ExecuteProject(context.Background(), f.tenant, f.actor, f.projectCommand(rental.CloseProject), func(context.Context, string, uuid.UUID) error { close(verified); <-finish; return nil })
		closed <- err
	}()
	<-verified
	// An inferred-project checkin must not wait for a gate while holding equipment.
	returned := make(chan error, 1)
	go func() {
		back := f.command(rental.Checkin, 1)
		back.ProjectID = nil
		back.Disposition = rental.Serviceable
		_, err := f.execute(back)
		returned <- err
	}()
	if err := waitRentalError(t, returned); err != nil {
		close(finish)
		t.Fatal(err)
	}
	close(finish)
	if err := waitRentalError(t, closed); err != nil {
		t.Fatal(err)
	}
}

func TestRentalProjectLifecycleReplayAndSharedOperationKeys(t *testing.T) {
	f := rentalTest(t, 2)
	c := f.projectCommand(rental.CloseProject)
	first, err := f.executeProject(c)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := f.repo.ExecuteProject(context.Background(), f.tenant, uuid.New(), c, func(context.Context, string, uuid.UUID) error { return apperrors.ErrNotFound })
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(retry)
	if string(a) != string(b) {
		t.Fatal("lifecycle retry changed accepted result")
	}
	c.Action = rental.OpenProject
	_, err = f.executeProject(c)
	requireConflict(t, err)
	equipmentCommand := f.command(rental.Allocate, 1)
	equipmentCommand.OperationID = c.OperationID
	_, err = f.execute(equipmentCommand)
	requireConflict(t, err)
	_, err = f.execute(f.command(rental.Allocate, 1))
	requireConflict(t, err)
	open := f.projectCommand(rental.OpenProject)
	var verification string
	_, err = f.repo.ExecuteProject(context.Background(), f.tenant, f.actor, open, func(_ context.Context, kind string, _ uuid.UUID) error { verification = kind; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if verification != "project_closed" {
		t.Fatal("open did not require terminal project reference")
	}
	f.must(t, f.command(rental.Allocate, 1))
	// A new tenant using the same operation ID cannot read another tenant's result.
	_, err = f.repo.ExecuteProject(context.Background(), uuid.New(), f.actor, c, func(context.Context, string, uuid.UUID) error { return apperrors.ErrNotFound })
	if err != apperrors.ErrNotFound {
		t.Fatalf("foreign tenant reused result: %v", err)
	}
}

func TestRentalProjectCloseOutboxFailureRollsBack(t *testing.T) {
	f := rentalTest(t, 1)
	f.must(t, f.command(rental.Allocate, 1))
	f.must(t, f.command(rental.Release, 0))
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox ADD CONSTRAINT fail_project_close CHECK(event_type<>'rental.close_project')`); err != nil {
		t.Fatal(err)
	}
	c := f.projectCommand(rental.CloseProject)
	if _, err := f.executeProject(c); err == nil {
		t.Fatal("expected outbox rejection")
	}
	var state string
	var saved int
	if err := f.pool.QueryRow(context.Background(), `SELECT state,(SELECT COUNT(*) FROM rental_operations WHERE operation_id=$3) FROM rental_project_gates WHERE tenant_id=$1 AND project_id=$2`, f.tenant, f.project, c.OperationID).Scan(&state, &saved); err != nil {
		t.Fatal(err)
	}
	if state != "open" || saved != 0 {
		t.Fatal("failed lifecycle transaction persisted partial result")
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE rental_outbox DROP CONSTRAINT fail_project_close`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.executeProject(c); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := f.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM rental_outbox WHERE operation_id=$1`, c.OperationID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatal("lifecycle event missing")
	}
}

func TestRentalProjectRejectsSupersededLifecycleReplays(t *testing.T) {
	f := rentalTest(t, 1)
	firstClose := f.projectCommand(rental.CloseProject)
	if _, err := f.executeProject(firstClose); err != nil {
		t.Fatal(err)
	}
	firstOpen := f.projectCommand(rental.OpenProject)
	if _, err := f.executeProject(firstOpen); err != nil {
		t.Fatal(err)
	}
	_, err := f.executeProject(firstClose)
	requireConflict(t, err)
	secondClose := f.projectCommand(rental.CloseProject)
	if _, err := f.executeProject(secondClose); err != nil {
		t.Fatal(err)
	}
	_, err = f.executeProject(firstOpen)
	requireConflict(t, err)
	// Matching the current state is insufficient after an intervening reopen.
	_, err = f.executeProject(firstClose)
	requireConflict(t, err)
	if _, err := f.executeProject(secondClose); err != nil {
		t.Fatalf("current generation retry failed: %v", err)
	}
	var state string
	var version, events int
	if err := f.pool.QueryRow(context.Background(), `SELECT state,version,(SELECT COUNT(*) FROM rental_outbox) FROM rental_project_gates WHERE tenant_id=$1 AND project_id=$2`, f.tenant, f.project).Scan(&state, &version, &events); err != nil {
		t.Fatal(err)
	}
	if state != "closed" || version != 3 || events != 3 {
		t.Fatalf("stale replay mutated lifecycle: %s version=%d events=%d", state, version, events)
	}
}
