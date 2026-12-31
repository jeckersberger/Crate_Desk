package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
)

type fakeRental struct {
	commands []rental.Command
	auth     string
	err      error
	accepted map[uuid.UUID]string
}

func (f *fakeRental) Execute(_ context.Context, auth string, cmd rental.Command) (*rental.Result, error) {
	f.commands = append(f.commands, cmd)
	f.auth = auth
	if f.err != nil {
		return nil, f.err
	}
	if f.accepted == nil {
		f.accepted = map[uuid.UUID]string{}
	}
	body, _ := json.Marshal(cmd)
	if previous, ok := f.accepted[cmd.OperationID]; ok && previous != string(body) {
		return nil, apperrors.ErrConflict
	}
	f.accepted[cmd.OperationID] = string(body)
	project := uuid.NewSHA1(uuid.NameSpaceOID, []byte("inferred-project"))
	if cmd.ProjectID != nil {
		project = *cmd.ProjectID
	}
	return &rental.Result{OperationID: cmd.OperationID, Action: cmd.Action, Allocation: rental.Allocation{ProjectID: project, EquipmentID: cmd.EquipmentID}}, nil
}
func (f *fakeRental) ListEquipment(context.Context, string, uuid.UUID) ([]rental.Allocation, error) {
	return nil, f.err
}

func movementRequest() BulkSyncRequest {
	equipment, project := uuid.New(), uuid.New()
	return BulkSyncRequest{Events: []BulkScanEvent{{EventID: uuid.NewString(), EquipmentID: &equipment, ProjectID: &project, Action: domain.ActionCheckout, Quantity: 2}}}
}

func TestMovementReplayAlwaysUsesCoreEvenWithLegacyProcessedInbox(t *testing.T) {
	core := &fakeRental{}
	logs := map[uuid.UUID]bool{}
	lookupInbox := 0
	repo := &mockScanEventRepo{
		isEventProcessedFn: func(context.Context, uuid.UUID, uuid.UUID) (bool, error) { lookupInbox++; return true, nil },
		createIfAbsentFn: func(_ context.Context, event *domain.ScanEvent) (bool, error) {
			if len(core.accepted) == 0 {
				t.Fatal("log before core acceptance")
			}
			exists := logs[event.ID]
			logs[event.ID] = true
			return !exists, nil
		},
	}
	svc := NewScanService(repo, &mockDeviceRepo{}, "", zerolog.Nop(), core)
	req := movementRequest()
	first, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req, "Bearer verified")
	if err != nil || first.Inserted != 1 {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req, "Bearer verified")
	if err != nil || second.Skipped != 1 {
		t.Fatalf("retry=%+v err=%v", second, err)
	}
	if lookupInbox != 0 || len(core.commands) != 2 || len(core.accepted) != 1 || len(logs) != 1 || core.auth != "Bearer verified" {
		t.Fatal("physical replay skipped authority or duplicated effect")
	}
	client, _ := uuid.Parse(req.Events[0].EventID)
	want := uuid.NewSHA1(uuid.NameSpaceOID, []byte(scanTenantID.String()+":"+client.String()))
	if core.commands[0].OperationID != want {
		t.Fatal("operation ID differs from legacy deterministic ID")
	}
}

func TestAcceptedMovementLogFailureRetriesSameCommand(t *testing.T) {
	core := &fakeRental{}
	attempts := 0
	repo := &mockScanEventRepo{createIfAbsentFn: func(context.Context, *domain.ScanEvent) (bool, error) {
		attempts++
		if attempts == 1 {
			return false, errors.New("database unavailable")
		}
		return true, nil
	}}
	svc := NewScanService(repo, &mockDeviceRepo{}, "", zerolog.Nop(), core)
	req := movementRequest()
	_, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req)
	var app *apperrors.AppError
	if !errors.As(err, &app) || app.HTTPStatus != 503 {
		t.Fatalf("expected retryable503, got%v", err)
	}
	if _, err = svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); err != nil {
		t.Fatal(err)
	}
	if len(core.accepted) != 1 || len(core.commands) != 2 || core.commands[0].OperationID != core.commands[1].OperationID {
		t.Fatal("retry changed accepted physical operation")
	}
}

func TestMovementPayloadConflictDoesNotLogAgain(t *testing.T) {
	core := &fakeRental{}
	logs := 0
	repo := &mockScanEventRepo{createIfAbsentFn: func(context.Context, *domain.ScanEvent) (bool, error) { logs++; return true, nil }}
	svc := NewScanService(repo, &mockDeviceRepo{}, "", zerolog.Nop(), core)
	req := movementRequest()
	if _, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); err != nil {
		t.Fatal(err)
	}
	req.Events[0].Quantity++
	if _, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expected conflict, got%v", err)
	}
	if logs != 1 {
		t.Fatal("conflicting operation recorded")
	}
}

func TestMovementCoreFailuresNeverLog(t *testing.T) {
	for _, failure := range []error{apperrors.ErrConflict, apperrors.ErrForbidden, apperrors.New("RENTAL_UNAVAILABLE", "unavailable", 503)} {
		core := &fakeRental{err: failure}
		logged := false
		repo := &mockScanEventRepo{createIfAbsentFn: func(context.Context, *domain.ScanEvent) (bool, error) { logged = true; return true, nil }}
		svc := NewScanService(repo, &mockDeviceRepo{}, "", zerolog.Nop(), core)
		_, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, movementRequest())
		if err != failure || logged {
			t.Fatalf("failure not preserved or logged: %v", err)
		}
	}
}

func TestMovementIDsAreTenantScoped(t *testing.T) {
	core := &fakeRental{}
	svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
	req := movementRequest()
	for _, tenant := range []uuid.UUID{uuid.New(), uuid.New()} {
		if _, err := svc.BulkSync(scanCtx, tenant, scanUserID, req); err != nil {
			t.Fatal(err)
		}
	}
	if len(core.accepted) != 2 || core.commands[0].OperationID == core.commands[1].OperationID {
		t.Fatal("tenants share operation key")
	}
}

func TestMovementValidationBeforeAnyEffect(t *testing.T) {
	for _, change := range []func(*BulkScanEvent){
		func(e *BulkScanEvent) { e.EventID = "" }, func(e *BulkScanEvent) { e.EventID = uuid.Nil.String() },
		func(e *BulkScanEvent) { e.Quantity = -1 }, func(e *BulkScanEvent) { e.ProjectID = nil },
		func(e *BulkScanEvent) { e.EquipmentID = nil }, func(e *BulkScanEvent) { e.Action = domain.ActionCheckin; e.Disposition = "unknown" },
		func(e *BulkScanEvent) { e.Action = domain.ActionCheckin; n := 6; e.ConditionRating = &n },
		func(e *BulkScanEvent) { empty := uuid.Nil; e.AllocationID = &empty },
	} {
		core := &fakeRental{}
		svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
		req := movementRequest()
		invalid := movementRequest().Events[0]
		change(&invalid)
		req.Events = append(req.Events, invalid)
		if _, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); err == nil {
			t.Fatal("invalid movement accepted")
		}
		if len(core.commands) != 0 {
			t.Fatal("partial effect before validation")
		}
	}
}

func TestCheckinConditionAndQuantityReachCoreAndLog(t *testing.T) {
	for _, tc := range []struct {
		rating         int
		explicit, want string
	}{
		{1, "", rental.Damaged}, {2, "", rental.Damaged}, {3, "", rental.Serviceable}, {4, "", rental.Serviceable}, {5, "", rental.Serviceable},
		{5, rental.Damaged, rental.Damaged}, {0, "", rental.Serviceable},
	} {
		core := &fakeRental{}
		var logged *domain.ScanEvent
		repo := &mockScanEventRepo{createIfAbsentFn: func(_ context.Context, e *domain.ScanEvent) (bool, error) { logged = e; return true, nil }}
		svc := NewScanService(repo, &mockDeviceRepo{}, "", zerolog.Nop(), core)
		item := CheckinItem{EventID: uuid.NewString(), EquipmentID: uuid.New(), Disposition: tc.explicit}
		if tc.rating != 0 {
			item.ConditionRating = &tc.rating
		}
		if _, err := svc.Checkin(scanCtx, scanTenantID, scanUserID, CheckinRequest{Items: []CheckinItem{item}}, "Bearer caller"); err != nil {
			t.Fatal(err)
		}
		cmd := core.commands[0]
		if cmd.Disposition != tc.want || cmd.Quantity != 1 || cmd.ProjectID != nil || logged.ProjectID == nil || logged.Disposition != tc.want || logged.Quantity != 1 {
			t.Fatalf("incorrect return:%+v log:%+v", cmd, logged)
		}
	}
}

func TestAllocationSelectorReachesCoreAndHistory(t *testing.T) {
	for _, action := range []string{"checkout", "checkin", "adhoc", "offline"} {
		t.Run(action, func(t *testing.T) {
			core := &fakeRental{}
			var logged *domain.ScanEvent
			repo := &mockScanEventRepo{createIfAbsentFn: func(_ context.Context, e *domain.ScanEvent) (bool, error) { logged = e; return true, nil }}
			svc := NewScanService(repo, &mockDeviceRepo{}, "", zerolog.Nop(), core)
			equipment, project, allocation := uuid.New(), uuid.New(), uuid.New()
			eventID := uuid.NewString()
			var err error
			switch action {
			case "checkout":
				_, err = svc.Checkout(scanCtx, scanTenantID, scanUserID, CheckoutRequest{ProjectID: project, Items: []CheckoutItem{{EventID: eventID, EquipmentID: equipment, AllocationID: &allocation}}})
			case "checkin":
				_, err = svc.Checkin(scanCtx, scanTenantID, scanUserID, CheckinRequest{ProjectID: &project, Items: []CheckinItem{{EventID: eventID, EquipmentID: equipment, AllocationID: &allocation}}})
			case "adhoc":
				_, err = svc.AdhocBooking(scanCtx, scanTenantID, scanUserID, AdhocBookingRequest{EventID: eventID, EquipmentID: &equipment, ProjectID: &project, AllocationID: &allocation})
			case "offline":
				_, err = svc.BulkSync(scanCtx, scanTenantID, scanUserID, BulkSyncRequest{Events: []BulkScanEvent{{EventID: eventID, EquipmentID: &equipment, ProjectID: &project, AllocationID: &allocation, Action: "checkout"}}})
			}
			if err != nil || len(core.commands) != 1 || core.commands[0].AllocationID == nil || *core.commands[0].AllocationID != allocation || logged == nil || logged.AllocationID == nil || *logged.AllocationID != allocation {
				t.Fatalf("allocation selector lost: %v", err)
			}
		})
	}
}

func TestSameEventCannotBeMovedToAnotherAllocation(t *testing.T) {
	core := &fakeRental{}
	logs := 0
	svc := NewScanService(&mockScanEventRepo{createIfAbsentFn: func(context.Context, *domain.ScanEvent) (bool, error) { logs++; return true, nil }}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
	req := movementRequest()
	a := uuid.New()
	req.Events[0].AllocationID = &a
	if _, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); err != nil {
		t.Fatal(err)
	}
	b := uuid.New()
	req.Events[0].AllocationID = &b
	if _, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("selector mutation accepted: %v", err)
	}
	if logs != 1 {
		t.Fatal("conflicting selector reached history")
	}
}

func TestBulkAnswersWithTheErrorWhenNothingWasDecided(t *testing.T) {
	two := movementRequest()
	two.Events = append(two.Events, movementRequest().Events...)
	for _, tc := range []struct {
		name string
		err  *apperrors.AppError
		req  BulkSyncRequest
	}{
		{"single refusal", apperrors.ErrConflict, movementRequest()}, {"single outage", apperrors.New("RENTAL_UNAVAILABLE", "x", 503), movementRequest()},
		{"outage", apperrors.New("RENTAL_UNAVAILABLE", "x", 503), two}, {"signed out", apperrors.ErrUnauthorized, two}, {"no permission", apperrors.ErrForbidden, two},
	} {
		core := &fakeRental{err: tc.err}
		svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
		if result, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, tc.req); !apperrors.Is(err, tc.err) || result != nil || len(core.commands) != 1 {
			t.Fatalf("%s: %+v, %v", tc.name, result, err)
		}
	}
	core := &fakeRental{err: apperrors.ErrConflict}
	svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
	if result, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, two); err != nil || result.Rejected != 2 || result.Inserted+result.Skipped != 0 {
		t.Fatalf("every refusal is a decision: %+v, %v", result, err)
	}
}
