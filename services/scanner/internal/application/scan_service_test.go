package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockScanEventRepo struct {
	createFn           func(ctx context.Context, event *domain.ScanEvent) error
	createIfAbsentFn   func(ctx context.Context, event *domain.ScanEvent) (bool, error)
	listFn             func(ctx context.Context, tenantID uuid.UUID, filter domain.ScanEventFilter) ([]*domain.ScanEvent, int64, error)
	existsByDedupFn    func(ctx context.Context, tenantID uuid.UUID, deviceID string, timestamp time.Time) (bool, error)
	isEventProcessedFn func(ctx context.Context, eventID uuid.UUID, tenantID uuid.UUID) (bool, error)
	markProcessedFn    func(ctx context.Context, eventID uuid.UUID, tenantID uuid.UUID, action string, barcode string) error
}

func (m *mockScanEventRepo) Create(ctx context.Context, event *domain.ScanEvent) error {
	if m.createFn != nil {
		return m.createFn(ctx, event)
	}
	return nil
}
func (m *mockScanEventRepo) CreateIfAbsent(ctx context.Context, event *domain.ScanEvent) (bool, error) {
	if m.createIfAbsentFn != nil {
		return m.createIfAbsentFn(ctx, event)
	}
	return true, nil
}
func (m *mockScanEventRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.ScanEventFilter) ([]*domain.ScanEvent, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return nil, 0, nil
}
func (m *mockScanEventRepo) ExistsByDedup(ctx context.Context, tenantID uuid.UUID, deviceID string, timestamp time.Time) (bool, error) {
	if m.existsByDedupFn != nil {
		return m.existsByDedupFn(ctx, tenantID, deviceID, timestamp)
	}
	return false, nil
}
func (m *mockScanEventRepo) IsEventProcessed(ctx context.Context, eventID uuid.UUID, tenantID uuid.UUID) (bool, error) {
	if m.isEventProcessedFn != nil {
		return m.isEventProcessedFn(ctx, eventID, tenantID)
	}
	return false, nil
}
func (m *mockScanEventRepo) MarkEventProcessed(ctx context.Context, eventID uuid.UUID, tenantID uuid.UUID, action string, barcode string) error {
	if m.markProcessedFn != nil {
		return m.markProcessedFn(ctx, eventID, tenantID, action, barcode)
	}
	return nil
}

type mockDeviceRepo struct {
	requestUpdateFn  func(ctx context.Context, tenantID uuid.UUID, id *uuid.UUID, versionCode int) (int64, error)
	upsertFn         func(ctx context.Context, device *domain.ScannerDevice) error
	listFn           func(ctx context.Context, tenantID uuid.UUID) ([]*domain.ScannerDevice, error)
	getByDeviceIDFn  func(ctx context.Context, tenantID uuid.UUID, deviceID string) (*domain.ScannerDevice, error)
	getByIDFn        func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ScannerDevice, error)
	updateLastSeenFn func(ctx context.Context, tenantID uuid.UUID, deviceID string) error
	setRingFn        func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, ring bool) error
}

func (m *mockDeviceRepo) RequestUpdate(ctx context.Context, tenantID uuid.UUID, id *uuid.UUID, versionCode int) (int64, error) {
	if m.requestUpdateFn != nil {
		return m.requestUpdateFn(ctx, tenantID, id, versionCode)
	}
	return 0, nil
}
func (m *mockDeviceRepo) Upsert(ctx context.Context, device *domain.ScannerDevice) error {
	if m.upsertFn != nil {
		return m.upsertFn(ctx, device)
	}
	return nil
}
func (m *mockDeviceRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.ScannerDevice, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}
func (m *mockDeviceRepo) GetByDeviceID(ctx context.Context, tenantID uuid.UUID, deviceID string) (*domain.ScannerDevice, error) {
	if m.getByDeviceIDFn != nil {
		return m.getByDeviceIDFn(ctx, tenantID, deviceID)
	}
	return &domain.ScannerDevice{DeviceID: deviceID}, nil
}
func (m *mockDeviceRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ScannerDevice, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ScannerDevice{ID: id}, nil
}
func (m *mockDeviceRepo) UpdateLastSeen(ctx context.Context, tenantID uuid.UUID, deviceID string) error {
	if m.updateLastSeenFn != nil {
		return m.updateLastSeenFn(ctx, tenantID, deviceID)
	}
	return nil
}
func (m *mockDeviceRepo) SetRingRequested(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, ring bool) error {
	if m.setRingFn != nil {
		return m.setRingFn(ctx, id, tenantID, ring)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

var (
	scanTenantID = uuid.New()
	scanUserID   = uuid.New()
	scanCtx      = context.Background()
)

func newTestScanService(er *mockScanEventRepo, dr *mockDeviceRepo) *ScanService {
	return NewScanService(er, dr, "", zerolog.Nop(), &fakeRental{})
}

// ---------------------------------------------------------------------------
// ScanService tests
// ---------------------------------------------------------------------------

func TestScanService_Scan_Success(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	event, err := svc.Scan(scanCtx, scanTenantID, scanUserID, ScanRequest{
		DeviceID: "dev-001",
		Barcode:  "BC123",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if event.Action != domain.ActionScan {
		t.Errorf("expected action %q, got %q", domain.ActionScan, event.Action)
	}
	if event.Barcode != "BC123" {
		t.Errorf("expected barcode BC123, got %q", event.Barcode)
	}
}

func TestScanService_Scan_MissingIdentifier(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	_, err := svc.Scan(scanCtx, scanTenantID, scanUserID, ScanRequest{DeviceID: "dev-001"})
	if !errors.Is(err, domain.ErrMissingIdentifier) {
		t.Fatalf("expected ErrMissingIdentifier, got %v", err)
	}
}

func TestScanService_Scan_RFIDOnly(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	event, err := svc.Scan(scanCtx, scanTenantID, scanUserID, ScanRequest{
		DeviceID: "dev-001",
		RFIDTag:  "RFID-ABC",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if event.RFIDTag != "RFID-ABC" {
		t.Errorf("expected rfid_tag RFID-ABC, got %q", event.RFIDTag)
	}
}

func TestScanService_Checkout_MissingProjectID(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	_, err := svc.Checkout(scanCtx, scanTenantID, scanUserID, CheckoutRequest{
		ProjectID: uuid.Nil,
		Items:     []CheckoutItem{{EquipmentID: uuid.New(), Barcode: "BC1"}},
	})
	if !errors.Is(err, domain.ErrMissingProjectID) {
		t.Fatalf("expected ErrMissingProjectID, got %v", err)
	}
}

func TestScanService_Checkout_Success(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	events, err := svc.Checkout(scanCtx, scanTenantID, scanUserID, CheckoutRequest{
		OperationID: uuid.NewString(),
		DeviceID:    "dev-001",
		ProjectID:   uuid.New(),
		Items: []CheckoutItem{
			{EquipmentID: uuid.New(), Barcode: "BC1"},
			{EquipmentID: uuid.New(), Barcode: "BC2"},
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(events) != 2 {
		t.Errorf("expected 2 events, got %d", len(events))
	}
}

func TestScanService_Checkout_RepoError(t *testing.T) {
	repo := &mockScanEventRepo{
		createIfAbsentFn: func(_ context.Context, _ *domain.ScanEvent) (bool, error) {
			return false, errors.New("db error")
		},
	}
	svc := newTestScanService(repo, &mockDeviceRepo{})

	_, err := svc.Checkout(scanCtx, scanTenantID, scanUserID, CheckoutRequest{
		OperationID: uuid.NewString(),
		ProjectID:   uuid.New(),
		Items:       []CheckoutItem{{EquipmentID: uuid.New(), Barcode: "BC1"}},
	})
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

func TestScanService_Checkin_Success(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	events, err := svc.Checkin(scanCtx, scanTenantID, scanUserID, CheckinRequest{
		OperationID: uuid.NewString(),
		DeviceID:    "dev-001",
		Items: []CheckinItem{
			{EquipmentID: uuid.New(), Barcode: "BC1"},
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(events) != 1 {
		t.Errorf("expected 1 event, got %d", len(events))
	}
	if events[0].Action != domain.ActionCheckin {
		t.Errorf("expected action %q, got %q", domain.ActionCheckin, events[0].Action)
	}
}

func TestScanService_BulkSync_Dedup(t *testing.T) {
	repo := &mockScanEventRepo{
		existsByDedupFn: func(_ context.Context, _ uuid.UUID, _ string, _ time.Time) (bool, error) {
			return true, nil
		},
	}
	svc := newTestScanService(repo, &mockDeviceRepo{})

	resp, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, BulkSyncRequest{
		Events: []BulkScanEvent{
			{DeviceID: "dev-001", Action: domain.ActionScan, Barcode: "BC1", Timestamp: time.Now()},
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if resp.Skipped != 1 {
		t.Errorf("expected 1 skipped, got %d", resp.Skipped)
	}
	if resp.Inserted != 0 {
		t.Errorf("expected 0 inserted, got %d", resp.Inserted)
	}
}

func TestScanService_BulkSync_InvalidAction(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	_, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, BulkSyncRequest{
		Events: []BulkScanEvent{
			{DeviceID: "dev-001", Action: "invalid_action", Barcode: "BC1", Timestamp: time.Now()},
		},
	})
	if !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatalf("expected invalid action error, got %v", err)
	}
}

func TestScanService_BulkSync_RetryWithoutInboxMarkDoesNotDuplicate(t *testing.T) {
	clientID := uuid.New()
	insertedIDs := map[uuid.UUID]bool{}
	repo := &mockScanEventRepo{
		createIfAbsentFn: func(_ context.Context, event *domain.ScanEvent) (bool, error) {
			if insertedIDs[event.ID] {
				return false, nil
			}
			insertedIDs[event.ID] = true
			return true, nil
		},
		markProcessedFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _, _ string) error {
			return errors.New("inbox unavailable")
		},
	}
	svc := newTestScanService(repo, &mockDeviceRepo{})
	req := BulkSyncRequest{Events: []BulkScanEvent{{
		EventID: clientID.String(), DeviceID: "dev-001", Action: domain.ActionScan,
		Barcode: "BC1", Timestamp: time.Now(),
	}}}
	first, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req)
	if err != nil || first.Inserted != 1 {
		t.Fatalf("first sync: result=%+v error=%v", first, err)
	}
	second, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, req)
	if err != nil || second.Inserted != 0 || second.Skipped != 1 {
		t.Fatalf("retry: result=%+v error=%v", second, err)
	}
	if len(insertedIDs) != 1 {
		t.Fatalf("expected one persisted event, got %d", len(insertedIDs))
	}
}

func TestScanService_BulkSync_InvalidEventIDDoesNotInsert(t *testing.T) {
	inserted := false
	repo := &mockScanEventRepo{
		createIfAbsentFn: func(_ context.Context, _ *domain.ScanEvent) (bool, error) {
			inserted = true
			return true, nil
		},
	}
	svc := newTestScanService(repo, &mockDeviceRepo{})
	_, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, BulkSyncRequest{Events: []BulkScanEvent{
		{EventID: uuid.NewString(), DeviceID: "dev-001", Action: domain.ActionScan, Barcode: "BC1", Timestamp: time.Now()},
		{EventID: "not-a-uuid", DeviceID: "dev-001", Action: domain.ActionScan, Barcode: "BC2", Timestamp: time.Now()},
	}})
	if err == nil || inserted {
		t.Fatalf("invalid batch must fail before inserts: error=%v inserted=%v", err, inserted)
	}
}

func TestScanService_BulkSync_EventIDDedup(t *testing.T) {
	eventID := uuid.New()
	repo := &mockScanEventRepo{
		isEventProcessedFn: func(_ context.Context, id uuid.UUID, _ uuid.UUID) (bool, error) {
			if id == eventID {
				return true, nil
			}
			return false, nil
		},
	}
	svc := newTestScanService(repo, &mockDeviceRepo{})

	resp, err := svc.BulkSync(scanCtx, scanTenantID, scanUserID, BulkSyncRequest{
		Events: []BulkScanEvent{
			{EventID: eventID.String(), DeviceID: "dev-001", Action: domain.ActionScan, Barcode: "BC1", Timestamp: time.Now()},
		},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if resp.Skipped != 1 {
		t.Errorf("expected 1 skipped for processed event, got %d", resp.Skipped)
	}
}

func TestScanService_AdhocBooking_Success(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})
	equipmentID, projectID := uuid.New(), uuid.New()

	event, err := svc.AdhocBooking(scanCtx, scanTenantID, scanUserID, AdhocBookingRequest{
		EventID: uuid.NewString(), EquipmentID: &equipmentID, ProjectID: &projectID,
		DeviceID: "dev-001",
		Barcode:  "BC999",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if event.Action != domain.ActionAdhocBooking {
		t.Errorf("expected action %q, got %q", domain.ActionAdhocBooking, event.Action)
	}
}

func TestScanService_AdhocBooking_MissingIdentifier(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	_, err := svc.AdhocBooking(scanCtx, scanTenantID, scanUserID, AdhocBookingRequest{DeviceID: "dev-001"})
	if !errors.Is(err, domain.ErrMissingIdentifier) {
		t.Fatalf("expected ErrMissingIdentifier, got %v", err)
	}
}

func TestScanService_ListEvents_DefaultPagination(t *testing.T) {
	called := false
	repo := &mockScanEventRepo{
		listFn: func(_ context.Context, _ uuid.UUID, f domain.ScanEventFilter) ([]*domain.ScanEvent, int64, error) {
			called = true
			if f.Page != 1 {
				t.Errorf("expected page=1, got %d", f.Page)
			}
			if f.PerPage != 20 {
				t.Errorf("expected perPage=20, got %d", f.PerPage)
			}
			return nil, 0, nil
		},
	}
	svc := newTestScanService(repo, &mockDeviceRepo{})
	_, _, _ = svc.ListEvents(scanCtx, scanTenantID, domain.ScanEventFilter{})
	if !called {
		t.Fatal("expected list to be called")
	}
}

func TestScanService_ProcessRFIDGate_EmptyTags(t *testing.T) {
	svc := newTestScanService(&mockScanEventRepo{}, &mockDeviceRepo{})

	result, err := svc.ProcessRFIDGate(scanCtx, scanTenantID, scanUserID, domain.RFIDGateEvent{
		GateID:       "gate-1",
		Direction:    "in",
		DetectedTags: nil,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.ProcessedCount != 0 {
		t.Errorf("expected 0 processed, got %d", result.ProcessedCount)
	}
}
