package application

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
)

type locationAuthority struct {
	fakeRental
	inferred uuid.UUID
}

func (f *locationAuthority) Execute(ctx context.Context, auth string, command rental.Command) (*rental.Result, error) {
	result, err := f.fakeRental.Execute(ctx, auth, command)
	if err != nil {
		return nil, err
	}
	result.StockRevision = 7
	if command.Action == rental.Checkin {
		result.ToLocationID = command.LocationID
	} else {
		result.FromLocationID = command.LocationID
		if command.LocationID == nil && !command.SourceUnassigned {
			result.FromLocationID = &f.inferred
		}
	}
	return result, nil
}

func TestLocationSelectorsReachAuthorityAndAcceptedHistory(t *testing.T) {
	for _, action := range []string{"checkout", "checkin", "adhoc", "bulk", "unassigned", "inferred"} {
		t.Run(action, func(t *testing.T) {
			core := &locationAuthority{inferred: uuid.New()}
			var logged *domain.ScanEvent
			repo := &mockScanEventRepo{createIfAbsentFn: func(_ context.Context, event *domain.ScanEvent) (bool, error) { logged = event; return true, nil }}
			svc := NewScanService(repo, &mockDeviceRepo{}, "", zerolog.Nop(), core)
			equipment, project, location := uuid.New(), uuid.New(), uuid.New()
			id := uuid.NewString()
			var err error
			switch action {
			case "checkout":
				_, err = svc.Checkout(scanCtx, scanTenantID, scanUserID, CheckoutRequest{ProjectID: project, Items: []CheckoutItem{{EventID: id, EquipmentID: equipment, LocationID: &location}}})
			case "checkin":
				_, err = svc.Checkin(scanCtx, scanTenantID, scanUserID, CheckinRequest{ProjectID: &project, Items: []CheckinItem{{EventID: id, EquipmentID: equipment, LocationID: &location}}})
			case "adhoc":
				_, err = svc.AdhocBooking(scanCtx, scanTenantID, scanUserID, AdhocBookingRequest{EventID: id, EquipmentID: &equipment, ProjectID: &project, LocationID: &location})
			default:
				var selector *uuid.UUID
				if action == "bulk" {
					selector = &location
				}
				result, e := svc.BulkSync(scanCtx, scanTenantID, scanUserID, BulkSyncRequest{Events: []BulkScanEvent{{EventID: id, EquipmentID: &equipment, ProjectID: &project, Action: "checkout", LocationID: selector, SourceUnassigned: action == "unassigned"}}})
				err = e
				if err == nil && (len(result.Events) != 1 || result.Events[0].StockRevision != 7) {
					t.Fatal("bulk ACK lost accepted physical receipt")
				}
			}
			if err != nil || logged == nil || len(core.commands) != 1 {
				t.Fatalf("location forwarding failed: %v", err)
			}
			command := core.commands[0]
			if logged.StockRevision != 7 {
				t.Fatal("receipt stock revision was lost")
			}
			if action == "unassigned" {
				if !command.SourceUnassigned || !logged.SourceUnassigned || logged.FromLocationID != nil {
					t.Fatal("unassigned source lost")
				}
			} else if action == "inferred" {
				if command.LocationID != nil || logged.LocationID != nil || logged.FromLocationID == nil || *logged.FromLocationID != core.inferred {
					t.Fatal("inferred source overwrote request identity")
				}
			} else {
				if command.LocationID == nil || *command.LocationID != location {
					t.Fatal("requested location not forwarded")
				}
				physical := logged.FromLocationID
				if action == "checkin" {
					physical = logged.ToLocationID
				}
				if physical == nil || *physical != location {
					t.Fatal("physical receipt not logged")
				}
			}
			body, _ := json.Marshal(logged)
			var fields map[string]any
			json.Unmarshal(body, &fields)
			for _, key := range []string{"from_location_id", "to_location_id", "stock_revision"} {
				if _, ok := fields[key]; !ok {
					t.Fatalf("receipt key %s omitted", key)
				}
			}
		})
	}
}

func TestLocationSelectionErrorsDoNotLogAcceptedMovements(t *testing.T) {
	for _, action := range []string{"checkout", "checkin"} {
		for _, invalid := range []string{"zero", "both", "upstream-conflict"} {
			t.Run(action+"/"+invalid, func(t *testing.T) {
				core := &locationAuthority{}
				logs := 0
				svc := NewScanService(&mockScanEventRepo{createIfAbsentFn: func(context.Context, *domain.ScanEvent) (bool, error) { logs++; return true, nil }}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
				req := movementRequest()
				req.Events[0].Action = action
				location := uuid.New()
				if invalid == "zero" {
					location = uuid.Nil
				}
				req.Events[0].LocationID = &location
				if invalid == "both" {
					req.Events[0].SourceUnassigned = true
				}
				if invalid == "upstream-conflict" {
					core.err = apperrors.ErrConflict
				}
				if result, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); err == nil || result != nil || logs != 0 {
					t.Fatal("failed location movement acknowledged")
				}
			})
		}
	}
}

func TestLocationReplayPreservesReceiptAndRejectsSelectorChanges(t *testing.T) {
	core := &locationAuthority{inferred: uuid.New()}
	logs := 0
	svc := NewScanService(&mockScanEventRepo{createIfAbsentFn: func(context.Context, *domain.ScanEvent) (bool, error) { logs++; return logs == 1, nil }}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
	req := movementRequest()
	for i := 0; i < 2; i++ {
		result, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req)
		if err != nil || len(result.Events) != 1 || result.Events[0].FromLocationID == nil || *result.Events[0].FromLocationID != core.inferred || result.Events[0].StockRevision != 7 {
			t.Fatalf("replay lost authority receipt: %v", err)
		}
	}
	location := uuid.New()
	req.Events[0].LocationID = &location
	if _, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("selector mutation accepted: %v", err)
	}
	req.Events[0].LocationID = nil
	req.Events[0].SourceUnassigned = true
	if _, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("unassigned mutation accepted: %v", err)
	}
	if logs != 2 {
		t.Fatal("changed request reached history")
	}
}
