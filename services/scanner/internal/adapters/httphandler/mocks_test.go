package httphandler_test

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock Scan Event Repository
// ---------------------------------------------------------------------------

type mockScanEventRepo struct {
	mu              sync.Mutex
	events          map[uuid.UUID]*domain.ScanEvent
	processedEvents map[uuid.UUID]bool
}

func newMockScanEventRepo() *mockScanEventRepo {
	return &mockScanEventRepo{
		events:          make(map[uuid.UUID]*domain.ScanEvent),
		processedEvents: make(map[uuid.UUID]bool),
	}
}

func (m *mockScanEventRepo) Create(_ context.Context, event *domain.ScanEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	event.CreatedAt = time.Now()
	m.events[event.ID] = event
	return nil
}

func (m *mockScanEventRepo) CreateIfAbsent(_ context.Context, event *domain.ScanEvent) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.events[event.ID]; exists {
		return false, nil
	}
	event.CreatedAt = time.Now()
	m.events[event.ID] = event
	return true, nil
}

func (m *mockScanEventRepo) List(_ context.Context, tenantID uuid.UUID, filter domain.ScanEventFilter) ([]*domain.ScanEvent, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.ScanEvent
	for _, ev := range m.events {
		if ev.TenantID != tenantID {
			continue
		}
		if filter.Action != nil && ev.Action != *filter.Action {
			continue
		}
		if filter.DeviceID != nil && ev.DeviceID != *filter.DeviceID {
			continue
		}
		result = append(result, ev)
	}
	total := int64(len(result))
	page := filter.Page
	if page < 1 {
		page = 1
	}
	perPage := filter.PerPage
	if perPage < 1 {
		perPage = 20
	}
	start := (page - 1) * perPage
	if start >= len(result) {
		return nil, total, nil
	}
	end := start + perPage
	if end > len(result) {
		end = len(result)
	}
	return result[start:end], total, nil
}

func (m *mockScanEventRepo) ExistsByDedup(_ context.Context, tenantID uuid.UUID, deviceID string, ts time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ev := range m.events {
		if ev.TenantID == tenantID && ev.DeviceID == deviceID && ev.Timestamp.Equal(ts) {
			return true, nil
		}
	}
	return false, nil
}

func (m *mockScanEventRepo) IsEventProcessed(_ context.Context, eventID uuid.UUID, _ uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.processedEvents[eventID], nil
}

func (m *mockScanEventRepo) MarkEventProcessed(_ context.Context, eventID uuid.UUID, _ uuid.UUID, _ string, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.processedEvents[eventID] = true
	return nil
}

// ---------------------------------------------------------------------------
// Mock Scan Session Repository
// ---------------------------------------------------------------------------

type mockScanSessionRepo struct {
	mu       sync.Mutex
	sessions map[uuid.UUID]*domain.ScanSession
	events   map[uuid.UUID][]*domain.ScanEvent // sessionID -> events
}

func newMockScanSessionRepo() *mockScanSessionRepo {
	return &mockScanSessionRepo{
		sessions: make(map[uuid.UUID]*domain.ScanSession),
		events:   make(map[uuid.UUID][]*domain.ScanEvent),
	}
}

func (m *mockScanSessionRepo) Create(_ context.Context, session *domain.ScanSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	session.CreatedAt = time.Now()
	m.sessions[session.ID] = session
	return nil
}

func (m *mockScanSessionRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.ScanSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok && s.TenantID == tenantID {
		return s, nil
	}
	return nil, domain.ErrSessionNotFound
}

func (m *mockScanSessionRepo) End(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok && s.TenantID == tenantID {
		if s.Status == domain.SessionStatusCompleted {
			return domain.ErrSessionAlreadyEnd
		}
		now := time.Now()
		s.EndedAt = &now
		s.Status = domain.SessionStatusCompleted
		return nil
	}
	return domain.ErrSessionNotFound
}

func (m *mockScanSessionRepo) UpdateSignature(_ context.Context, id, tenantID uuid.UUID, sig string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok && s.TenantID == tenantID {
		s.SignatureData = sig
		return nil
	}
	return domain.ErrSessionNotFound
}

func (m *mockScanSessionRepo) IncrementItems(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok && s.TenantID == tenantID {
		s.ItemsCount++
		return nil
	}
	return domain.ErrSessionNotFound
}

func (m *mockScanSessionRepo) GetSessionEvents(_ context.Context, sessionID, _ uuid.UUID) ([]*domain.ScanEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.events[sessionID], nil
}

// seed helpers

func (m *mockScanSessionRepo) seedSession(s *domain.ScanSession) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = s
}

// ---------------------------------------------------------------------------
// Mock Scanner Device Repository
// ---------------------------------------------------------------------------

type mockScannerDeviceRepo struct {
	mu      sync.Mutex
	devices map[uuid.UUID]*domain.ScannerDevice
}

func newMockScannerDeviceRepo() *mockScannerDeviceRepo {
	return &mockScannerDeviceRepo{devices: make(map[uuid.UUID]*domain.ScannerDevice)}
}

func (m *mockScannerDeviceRepo) Upsert(_ context.Context, device *domain.ScannerDevice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Check if device_id already exists for this tenant -> update
	for _, d := range m.devices {
		if d.TenantID == device.TenantID && d.DeviceID == device.DeviceID {
			d.DeviceName = device.DeviceName
			d.DeviceType = device.DeviceType
			d.FCMToken = device.FCMToken
			d.LastSeen = device.LastSeen
			return nil
		}
	}
	device.CreatedAt = time.Now()
	m.devices[device.ID] = device
	return nil
}

func (m *mockScannerDeviceRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.ScannerDevice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.ScannerDevice
	for _, d := range m.devices {
		if d.TenantID == tenantID {
			result = append(result, d)
		}
	}
	return result, nil
}

func (m *mockScannerDeviceRepo) GetByDeviceID(_ context.Context, tenantID uuid.UUID, deviceID string) (*domain.ScannerDevice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.devices {
		if d.TenantID == tenantID && d.DeviceID == deviceID {
			return d, nil
		}
	}
	return nil, domain.ErrDeviceNotFound
}

func (m *mockScannerDeviceRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.ScannerDevice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.devices[id]; ok && d.TenantID == tenantID {
		return d, nil
	}
	return nil, domain.ErrDeviceNotFound
}

func (m *mockScannerDeviceRepo) UpdateLastSeen(_ context.Context, tenantID uuid.UUID, deviceID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.devices {
		if d.TenantID == tenantID && d.DeviceID == deviceID {
			now := time.Now()
			d.LastSeen = &now
			return nil
		}
	}
	return nil
}

func (m *mockScannerDeviceRepo) SetRingRequested(_ context.Context, id, tenantID uuid.UUID, ring bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.devices[id]; ok && d.TenantID == tenantID {
		d.RingRequested = ring
		return nil
	}
	return domain.ErrDeviceNotFound
}

// seed helper

func (m *mockScannerDeviceRepo) seedDevice(d *domain.ScannerDevice) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices[d.ID] = d
}

func (m *mockScannerDeviceRepo) RequestUpdate(_ context.Context, _ uuid.UUID, _ *uuid.UUID, _ int) (int64, error) {
	return int64(len(m.devices)), nil
}
