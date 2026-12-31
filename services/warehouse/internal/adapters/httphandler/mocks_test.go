package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// --- Mock Warehouse Repository ---

type mockWarehouseRepo struct {
	warehouses map[uuid.UUID]*domain.Warehouse
}

func newMockWarehouseRepo() *mockWarehouseRepo {
	return &mockWarehouseRepo{warehouses: make(map[uuid.UUID]*domain.Warehouse)}
}

func (m *mockWarehouseRepo) Create(_ context.Context, w *domain.Warehouse) error {
	m.warehouses[w.ID] = w
	return nil
}

func (m *mockWarehouseRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Warehouse, error) {
	if w, ok := m.warehouses[id]; ok && w.TenantID == tenantID {
		return w, nil
	}
	return nil, domain.ErrWarehouseNotFound
}

func (m *mockWarehouseRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.Warehouse, error) {
	var result []*domain.Warehouse
	for _, w := range m.warehouses {
		if w.TenantID == tenantID {
			result = append(result, w)
		}
	}
	return result, nil
}

func (m *mockWarehouseRepo) Update(_ context.Context, w *domain.Warehouse) error {
	m.warehouses[w.ID] = w
	return nil
}

func (m *mockWarehouseRepo) PlaceIDs(_ context.Context, id, tenantID uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{id}, nil
}

// mockStock answers for the inventory service and remembers the caller's token.
type mockStock struct {
	found         domain.PlaceStock
	err           error
	authorization string
}

func (m *mockStock) PlaceStock(_ context.Context, authorization string, _ []uuid.UUID) (domain.PlaceStock, error) {
	m.authorization = authorization
	return m.found, m.err
}

// --- Mock Zone Repository ---

type mockZoneRepo struct {
	zones map[uuid.UUID]*domain.Zone
}

func newMockZoneRepo() *mockZoneRepo {
	return &mockZoneRepo{zones: make(map[uuid.UUID]*domain.Zone)}
}

func (m *mockZoneRepo) Create(_ context.Context, z *domain.Zone) error {
	m.zones[z.ID] = z
	return nil
}

func (m *mockZoneRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.Zone, error) {
	var result []*domain.Zone
	for _, z := range m.zones {
		if z.TenantID == tenantID {
			result = append(result, z)
		}
	}
	return result, nil
}

func (m *mockZoneRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Zone, error) {
	if z, ok := m.zones[id]; ok && z.TenantID == tenantID {
		return z, nil
	}
	return nil, domain.ErrZoneNotFound
}

func (m *mockZoneRepo) Update(_ context.Context, z *domain.Zone) error {
	if _, ok := m.zones[z.ID]; !ok {
		return domain.ErrZoneNotFound
	}
	m.zones[z.ID] = z
	return nil
}

// --- Mock Rack Repository ---

type mockRackRepo struct {
	racks map[uuid.UUID]*domain.Rack
}

func newMockRackRepo() *mockRackRepo {
	return &mockRackRepo{racks: make(map[uuid.UUID]*domain.Rack)}
}

func (m *mockRackRepo) Create(_ context.Context, r *domain.Rack) error {
	m.racks[r.ID] = r
	return nil
}

func (m *mockRackRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.Rack, error) {
	var result []*domain.Rack
	for _, r := range m.racks {
		if r.TenantID == tenantID {
			result = append(result, r)
		}
	}
	return result, nil
}

func (m *mockRackRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Rack, error) {
	if r, ok := m.racks[id]; ok && r.TenantID == tenantID {
		return r, nil
	}
	return nil, domain.ErrRackNotFound
}

func (m *mockRackRepo) Update(_ context.Context, r *domain.Rack) error {
	m.racks[r.ID] = r
	return nil
}

// --- Mock StockLocation Repository ---

type mockLocationRepo struct {
	locations map[uuid.UUID]*domain.StockLocation
}

func newMockLocationRepo() *mockLocationRepo {
	return &mockLocationRepo{locations: make(map[uuid.UUID]*domain.StockLocation)}
}

func (m *mockLocationRepo) Create(_ context.Context, l *domain.StockLocation) error {
	m.locations[l.ID] = l
	return nil
}

func (m *mockLocationRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.StockLocation, error) {
	if l, ok := m.locations[id]; ok && l.TenantID == tenantID {
		return l, nil
	}
	return nil, domain.ErrLocationNotFound
}

func (m *mockLocationRepo) List(_ context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.StockLocation, int64, error) {
	var result []*domain.StockLocation
	for _, l := range m.locations {
		if l.TenantID == tenantID {
			result = append(result, l)
		}
	}
	total := int64(len(result))
	if page < 1 {
		page = 1
	}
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

func (m *mockLocationRepo) Update(_ context.Context, l *domain.StockLocation) error {
	current, ok := m.locations[l.ID]
	if !ok || current.TenantID != l.TenantID {
		return domain.ErrLocationNotFound
	}
	m.locations[l.ID] = l
	return nil
}

func (m *mockLocationRepo) Directory(_ context.Context, tenantID uuid.UUID) ([]*domain.DirectoryPlace, error) {
	var result []*domain.DirectoryPlace
	for _, l := range m.locations {
		if l.TenantID == tenantID {
			result = append(result, &domain.DirectoryPlace{LocationID: l.ID, Code: l.Code, WarehouseID: l.WarehouseID, IsActive: l.IsActive})
		}
	}
	return result, nil
}

// --- Mock Movement Repository ---

type mockMovementRepo struct {
	movements map[uuid.UUID]*domain.Movement
}

func newMockMovementRepo() *mockMovementRepo {
	return &mockMovementRepo{movements: make(map[uuid.UUID]*domain.Movement)}
}

func (m *mockMovementRepo) Create(_ context.Context, mv *domain.Movement) error {
	m.movements[mv.ID] = mv
	return nil
}

func (m *mockMovementRepo) List(_ context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.Movement, int64, error) {
	var result []*domain.Movement
	for _, mv := range m.movements {
		if mv.TenantID == tenantID {
			result = append(result, mv)
		}
	}
	total := int64(len(result))
	if page < 1 {
		page = 1
	}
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

// --- Mock InventoryCheck Repository ---

type mockInventoryCheckRepo struct {
	checks map[uuid.UUID]*domain.InventoryCheck
	items  map[uuid.UUID][]*domain.InventoryCheckItem
}

func newMockInventoryCheckRepo() *mockInventoryCheckRepo {
	return &mockInventoryCheckRepo{
		checks: make(map[uuid.UUID]*domain.InventoryCheck),
		items:  make(map[uuid.UUID][]*domain.InventoryCheckItem),
	}
}

func (m *mockInventoryCheckRepo) Create(_ context.Context, c *domain.InventoryCheck) error {
	m.checks[c.ID] = c
	return nil
}

func (m *mockInventoryCheckRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.InventoryCheck, error) {
	if c, ok := m.checks[id]; ok && c.TenantID == tenantID {
		return c, nil
	}
	return nil, domain.ErrCheckNotFound
}

func (m *mockInventoryCheckRepo) List(_ context.Context, tenantID uuid.UUID, page, perPage int) ([]*domain.InventoryCheck, int64, error) {
	var result []*domain.InventoryCheck
	for _, c := range m.checks {
		if c.TenantID == tenantID {
			result = append(result, c)
		}
	}
	total := int64(len(result))
	if page < 1 {
		page = 1
	}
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

func (m *mockInventoryCheckRepo) Complete(_ context.Context, c *domain.InventoryCheck) error {
	m.checks[c.ID] = c
	return nil
}

func (m *mockInventoryCheckRepo) CreateItem(_ context.Context, item *domain.InventoryCheckItem) error {
	m.items[item.CheckID] = append(m.items[item.CheckID], item)
	return nil
}

func (m *mockInventoryCheckRepo) ScanItem(_ context.Context, checkID, _ uuid.UUID) error {
	return nil
}

func (m *mockInventoryCheckRepo) GetItems(_ context.Context, checkID uuid.UUID) ([]*domain.InventoryCheckItem, error) {
	return m.items[checkID], nil
}

func (m *mockInventoryCheckRepo) CountExpected(_ context.Context, _ uuid.UUID) (int, error) {
	return 10, nil
}

func (m *mockInventoryCheckRepo) CountFound(_ context.Context, _ uuid.UUID) (int, error) {
	return 8, nil
}

// --- Mock Transfer Repository ---

type mockTransferRepo struct {
	transfers map[uuid.UUID]*domain.WarehouseTransfer
	items     map[uuid.UUID][]*domain.WarehouseTransferItem
}

func newMockTransferRepo() *mockTransferRepo {
	return &mockTransferRepo{
		transfers: make(map[uuid.UUID]*domain.WarehouseTransfer),
		items:     make(map[uuid.UUID][]*domain.WarehouseTransferItem),
	}
}

func (m *mockTransferRepo) Create(_ context.Context, t *domain.WarehouseTransfer, items []*domain.WarehouseTransferItem) error {
	m.transfers[t.ID] = t
	m.items[t.ID] = items
	return nil
}

func (m *mockTransferRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.WarehouseTransferWithItems, error) {
	if t, ok := m.transfers[id]; ok && t.TenantID == tenantID {
		return &domain.WarehouseTransferWithItems{
			WarehouseTransfer: t,
			Items:             m.items[id],
		}, nil
	}
	return nil, domain.ErrTransferNotFound
}

func (m *mockTransferRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.WarehouseTransfer, error) {
	var result []*domain.WarehouseTransfer
	for _, t := range m.transfers {
		if t.TenantID == tenantID {
			result = append(result, t)
		}
	}
	return result, nil
}

func (m *mockTransferRepo) Complete(_ context.Context, id, tenantID uuid.UUID) (*domain.WarehouseTransfer, error) {
	if t, ok := m.transfers[id]; ok && t.TenantID == tenantID {
		if t.Status == domain.TransferStatusCompleted || t.Status == domain.TransferStatusCancelled {
			return nil, domain.ErrTransferAlreadyDone
		}
		t.Status = domain.TransferStatusCompleted
		return t, nil
	}
	return nil, domain.ErrTransferNotFound
}
