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

func newTestDeviceService(dr *mockDeviceRepo) *DeviceService {
	return NewDeviceService(dr, zerolog.Nop())
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestDeviceService_Register_Success(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{})

	dev, err := svc.Register(scanCtx, scanTenantID, RegisterDeviceRequest{
		DeviceID:   "scanner-42",
		DeviceName: "Urovo DT50S",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if dev.DeviceID != "scanner-42" {
		t.Errorf("expected device_id 'scanner-42', got %q", dev.DeviceID)
	}
	if dev.DeviceType != "cf-h906" {
		t.Errorf("expected default device_type 'cf-h906', got %q", dev.DeviceType)
	}
}

func TestDeviceService_Register_MissingDeviceID(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{})

	_, err := svc.Register(scanCtx, scanTenantID, RegisterDeviceRequest{})
	if !errors.Is(err, domain.ErrMissingDeviceID) {
		t.Fatalf("expected ErrMissingDeviceID, got %v", err)
	}
}

func TestDeviceService_Register_CustomType(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{})

	dev, err := svc.Register(scanCtx, scanTenantID, RegisterDeviceRequest{
		DeviceID:   "scanner-42",
		DeviceType: "urovo-dt50s",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if dev.DeviceType != "urovo-dt50s" {
		t.Errorf("expected device_type 'urovo-dt50s', got %q", dev.DeviceType)
	}
}

func TestDeviceService_Register_RepoError(t *testing.T) {
	dr := &mockDeviceRepo{
		upsertFn: func(_ context.Context, _ *domain.ScannerDevice) error {
			return errors.New("db error")
		},
	}
	svc := newTestDeviceService(dr)

	_, err := svc.Register(scanCtx, scanTenantID, RegisterDeviceRequest{DeviceID: "s1"})
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

func TestDeviceService_CheckRing_MissingDeviceID(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{})

	_, err := svc.CheckRing(scanCtx, scanTenantID, "")
	if !errors.Is(err, domain.ErrMissingDeviceID) {
		t.Fatalf("expected ErrMissingDeviceID, got %v", err)
	}
}

func TestDeviceService_CheckRing_Success(t *testing.T) {
	dr := &mockDeviceRepo{
		getByDeviceIDFn: func(_ context.Context, _ uuid.UUID, _ string) (*domain.ScannerDevice, error) {
			return &domain.ScannerDevice{RingRequested: true}, nil
		},
	}
	svc := newTestDeviceService(dr)

	commands, err := svc.CheckRing(scanCtx, scanTenantID, "dev-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !commands.RingRequested || commands.UpdateRequestedAt != nil {
		t.Error("expected ring_requested=true")
	}
}

func TestDeviceService_AckRing_MissingDeviceID(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{})

	err := svc.AckRing(scanCtx, scanTenantID, RingAckRequest{})
	if !errors.Is(err, domain.ErrMissingDeviceID) {
		t.Fatalf("expected ErrMissingDeviceID, got %v", err)
	}
}

func TestDeviceService_AckRing_Success(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{})

	err := svc.AckRing(scanCtx, scanTenantID, RingAckRequest{DeviceID: "dev-1"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestDeviceService_TriggerRing_Success(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{})

	err := svc.TriggerRing(scanCtx, uuid.New(), scanTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestDeviceService_List_Success(t *testing.T) {
	dr := &mockDeviceRepo{
		listFn: func(_ context.Context, _ uuid.UUID) ([]*domain.ScannerDevice, error) {
			return []*domain.ScannerDevice{{DeviceID: "d1"}, {DeviceID: "d2"}}, nil
		},
	}
	svc := newTestDeviceService(dr)

	devices, err := svc.List(scanCtx, scanTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(devices) != 2 {
		t.Errorf("expected 2 devices, got %d", len(devices))
	}
}

func TestDeviceService_PendingUpdateIsAnsweredUntilInstalled(t *testing.T) {
	requested := time.Now()
	device := &domain.ScannerDevice{AppVersionCode: 20400, UpdateVersionCode: 20401, UpdateRequestedAt: &requested}
	svc := newTestDeviceService(&mockDeviceRepo{
		getByDeviceIDFn: func(context.Context, uuid.UUID, string) (*domain.ScannerDevice, error) { return device, nil },
	})
	for _, test := range []struct {
		installed int
		open      bool
	}{{20400, true}, {20401, false}, {20500, false}} {
		device.AppVersionCode = test.installed
		commands, err := svc.CheckRing(scanCtx, scanTenantID, "dev-1")
		if err != nil || (commands.UpdateRequestedAt != nil) != test.open {
			t.Errorf("installed %d: %+v, %v", test.installed, commands, err)
		}
	}
}

func TestDeviceService_RefusesImpossibleVersions(t *testing.T) {
	svc := newTestDeviceService(&mockDeviceRepo{
		requestUpdateFn: func(context.Context, uuid.UUID, *uuid.UUID, int) (int64, error) { return 2, nil },
	})
	for _, code := range []int{-1, 0, 1_000_000_000} {
		if _, err := svc.RequestUpdate(scanCtx, scanTenantID, RequestUpdateRequest{VersionCode: code}); !errors.Is(err, domain.ErrInvalidAppVersion) {
			t.Errorf("version %d accepted: %v", code, err)
		}
	}
	if count, err := svc.RequestUpdate(scanCtx, scanTenantID, RequestUpdateRequest{VersionCode: 20400}); err != nil || count != 2 {
		t.Errorf("valid request: %d, %v", count, err)
	}
	if _, err := svc.Register(scanCtx, scanTenantID, RegisterDeviceRequest{DeviceID: "a", AppVersionCode: -1}); !errors.Is(err, domain.ErrInvalidAppVersion) {
		t.Errorf("negative version registered: %v", err)
	}
}
