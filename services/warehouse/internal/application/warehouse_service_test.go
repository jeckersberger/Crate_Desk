package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockWarehouseRepo struct {
	createFn  func(ctx context.Context, w *domain.Warehouse) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Warehouse, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Warehouse, error)
}

func (m *mockWarehouseRepo) Create(ctx context.Context, w *domain.Warehouse) error {
	if m.createFn != nil {
		return m.createFn(ctx, w)
	}
	return nil
}
func (m *mockWarehouseRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Warehouse, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Warehouse{ID: id, TenantID: tenantID, Name: "Main"}, nil
}
func (m *mockWarehouseRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Warehouse, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}

func (m *mockWarehouseRepo) Update(context.Context, *domain.Warehouse) error { return nil }
func (m *mockWarehouseRepo) PlaceIDs(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

type mockStock struct{ found domain.PlaceStock }

func (m *mockStock) PlaceStock(context.Context, string, []uuid.UUID) (domain.PlaceStock, error) {
	return m.found, nil
}

type mockZoneRepo struct {
	createFn  func(ctx context.Context, z *domain.Zone) error
	listFn    func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Zone, error)
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Zone, error)
	updateFn  func(ctx context.Context, z *domain.Zone) error
}

func (m *mockZoneRepo) Create(ctx context.Context, z *domain.Zone) error {
	if m.createFn != nil {
		return m.createFn(ctx, z)
	}
	return nil
}
func (m *mockZoneRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Zone, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}
func (m *mockZoneRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Zone, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Zone{ID: id, TenantID: tenantID, Name: "Zone A"}, nil
}
func (m *mockZoneRepo) Update(ctx context.Context, z *domain.Zone) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, z)
	}
	return nil
}

type mockRackRepo struct {
	createFn func(ctx context.Context, r *domain.Rack) error
	listFn   func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Rack, error)
}

func (m *mockRackRepo) Create(ctx context.Context, r *domain.Rack) error {
	if m.createFn != nil {
		return m.createFn(ctx, r)
	}
	return nil
}
func (m *mockRackRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Rack, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}

func (m *mockRackRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Rack, error) {
	return &domain.Rack{ID: id, TenantID: tenantID, Name: "Regal", Levels: 1, BaysPerLevel: 1}, nil
}
func (m *mockRackRepo) Update(context.Context, *domain.Rack) error { return nil }

type mockLocationRepo struct {
	createFn  func(ctx context.Context, l *domain.StockLocation) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.StockLocation, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*domain.StockLocation, int64, error)
	updateFn  func(ctx context.Context, l *domain.StockLocation) error
}

func (m *mockLocationRepo) Create(ctx context.Context, l *domain.StockLocation) error {
	if m.createFn != nil {
		return m.createFn(ctx, l)
	}
	return nil
}
func (m *mockLocationRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.StockLocation, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.StockLocation{ID: id, TenantID: tenantID}, nil
}
func (m *mockLocationRepo) List(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*domain.StockLocation, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, page, perPage)
	}
	return nil, 0, nil
}
func (m *mockLocationRepo) Update(ctx context.Context, l *domain.StockLocation) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, l)
	}
	return nil
}

func (m *mockLocationRepo) Directory(context.Context, uuid.UUID) ([]*domain.DirectoryPlace, error) {
	return nil, nil
}

type mockMovementRepo struct {
	createFn func(ctx context.Context, mv *domain.Movement) error
	listFn   func(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*domain.Movement, int64, error)
}

func (m *mockMovementRepo) Create(ctx context.Context, mv *domain.Movement) error {
	if m.createFn != nil {
		return m.createFn(ctx, mv)
	}
	return nil
}
func (m *mockMovementRepo) List(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*domain.Movement, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, page, perPage)
	}
	return nil, 0, nil
}

type mockCheckRepo struct {
	createFn      func(ctx context.Context, c *domain.InventoryCheck) error
	getByIDFn     func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InventoryCheck, error)
	listFn        func(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*domain.InventoryCheck, int64, error)
	completeFn    func(ctx context.Context, c *domain.InventoryCheck) error
	createItemFn  func(ctx context.Context, item *domain.InventoryCheckItem) error
	scanItemFn    func(ctx context.Context, checkID uuid.UUID, equipmentID uuid.UUID) error
	getItemsFn    func(ctx context.Context, checkID uuid.UUID) ([]*domain.InventoryCheckItem, error)
	countExpected func(ctx context.Context, checkID uuid.UUID) (int, error)
	countFound    func(ctx context.Context, checkID uuid.UUID) (int, error)
}

func (m *mockCheckRepo) Create(ctx context.Context, c *domain.InventoryCheck) error {
	if m.createFn != nil {
		return m.createFn(ctx, c)
	}
	return nil
}
func (m *mockCheckRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InventoryCheck, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.InventoryCheck{ID: id, TenantID: tenantID, Status: domain.CheckStatusInProgress}, nil
}
func (m *mockCheckRepo) List(ctx context.Context, tenantID uuid.UUID, page int, perPage int) ([]*domain.InventoryCheck, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, page, perPage)
	}
	return nil, 0, nil
}
func (m *mockCheckRepo) Complete(ctx context.Context, c *domain.InventoryCheck) error {
	if m.completeFn != nil {
		return m.completeFn(ctx, c)
	}
	return nil
}
func (m *mockCheckRepo) CreateItem(ctx context.Context, item *domain.InventoryCheckItem) error {
	if m.createItemFn != nil {
		return m.createItemFn(ctx, item)
	}
	return nil
}
func (m *mockCheckRepo) ScanItem(ctx context.Context, checkID uuid.UUID, equipmentID uuid.UUID) error {
	if m.scanItemFn != nil {
		return m.scanItemFn(ctx, checkID, equipmentID)
	}
	return nil
}
func (m *mockCheckRepo) GetItems(ctx context.Context, checkID uuid.UUID) ([]*domain.InventoryCheckItem, error) {
	if m.getItemsFn != nil {
		return m.getItemsFn(ctx, checkID)
	}
	return nil, nil
}
func (m *mockCheckRepo) CountExpected(ctx context.Context, checkID uuid.UUID) (int, error) {
	if m.countExpected != nil {
		return m.countExpected(ctx, checkID)
	}
	return 10, nil
}
func (m *mockCheckRepo) CountFound(ctx context.Context, checkID uuid.UUID) (int, error) {
	if m.countFound != nil {
		return m.countFound(ctx, checkID)
	}
	return 8, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

var (
	whTenantID = uuid.New()
	whCtx      = context.Background()
	whUserID   = uuid.New()
)

// ---------------------------------------------------------------------------
// WarehouseService tests
// ---------------------------------------------------------------------------

func TestWarehouseService_Create_Success(t *testing.T) {
	svc := NewWarehouseService(&mockWarehouseRepo{}, &mockStock{}, zerolog.Nop())
	w, err := svc.Create(whCtx, whTenantID, CreateWarehouseRequest{Name: "Main Warehouse"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if w.Name != "Main Warehouse" {
		t.Errorf("expected name 'Main Warehouse', got %q", w.Name)
	}
	if !w.IsActive {
		t.Error("expected warehouse to be active by default")
	}
}

func TestWarehouseService_Create_EmptyName(t *testing.T) {
	svc := NewWarehouseService(&mockWarehouseRepo{}, &mockStock{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, CreateWarehouseRequest{})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestWarehouseService_Create_RepoError(t *testing.T) {
	repo := &mockWarehouseRepo{createFn: func(_ context.Context, _ *domain.Warehouse) error {
		return errors.New("db error")
	}}
	svc := NewWarehouseService(repo, &mockStock{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, CreateWarehouseRequest{Name: "Test"})
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

// ---------------------------------------------------------------------------
// ZoneService tests
// ---------------------------------------------------------------------------

func TestZoneService_Create_Success(t *testing.T) {
	svc := NewZoneService(&mockZoneRepo{}, &mockWarehouseRepo{}, zerolog.Nop())
	z, err := svc.Create(whCtx, whTenantID, CreateZoneRequest{
		WarehouseID: uuid.New(),
		Name:        "Zone A",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if z.Name != "Zone A" {
		t.Errorf("expected name 'Zone A', got %q", z.Name)
	}
}

func TestZoneService_Create_EmptyName(t *testing.T) {
	svc := NewZoneService(&mockZoneRepo{}, &mockWarehouseRepo{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, CreateZoneRequest{WarehouseID: uuid.New()})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestZoneService_Create_MissingWarehouseID(t *testing.T) {
	svc := NewZoneService(&mockZoneRepo{}, &mockWarehouseRepo{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, CreateZoneRequest{Name: "Zone A"})
	if err == nil {
		t.Fatal("expected error for missing warehouse_id")
	}
}

func TestZoneService_Update_EmptyName(t *testing.T) {
	svc := NewZoneService(&mockZoneRepo{}, &mockWarehouseRepo{}, zerolog.Nop())
	emptyName := ""
	_, err := svc.Update(whCtx, uuid.New(), whTenantID, UpdateZoneRequest{Name: &emptyName})
	if err == nil {
		t.Fatal("expected error for empty zone name")
	}
}

// ---------------------------------------------------------------------------
// RackService tests
// ---------------------------------------------------------------------------

func TestRackService_Create_Success(t *testing.T) {
	svc := NewRackService(&mockRackRepo{}, &mockZoneRepo{}, zerolog.Nop())
	r, err := svc.Create(whCtx, whTenantID, CreateRackRequest{
		ZoneID: uuid.New(),
		Name:   "Rack 1",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if r.Levels != 4 {
		t.Errorf("expected default levels=4, got %d", r.Levels)
	}
	if r.BaysPerLevel != 6 {
		t.Errorf("expected default bays=6, got %d", r.BaysPerLevel)
	}
}

func TestRackService_Create_EmptyName(t *testing.T) {
	svc := NewRackService(&mockRackRepo{}, &mockZoneRepo{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, CreateRackRequest{ZoneID: uuid.New()})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestRackService_Create_MissingZoneID(t *testing.T) {
	svc := NewRackService(&mockRackRepo{}, &mockZoneRepo{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, CreateRackRequest{Name: "R1"})
	if err == nil {
		t.Fatal("expected error for missing zone_id")
	}
}

// ---------------------------------------------------------------------------
// LocationService tests
// ---------------------------------------------------------------------------

func TestLocationService_Create_Success(t *testing.T) {
	svc := NewLocationService(&mockLocationRepo{}, &mockRackRepo{}, &mockZoneRepo{}, &mockWarehouseRepo{}, &mockStock{}, zerolog.Nop())
	loc, err := svc.Create(whCtx, whTenantID, CreateLocationRequest{Code: "A-01-01"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if loc.Code != "A-01-01" {
		t.Errorf("expected code 'A-01-01', got %q", loc.Code)
	}
	if !loc.IsActive {
		t.Error("expected location to be active by default")
	}
}

func TestLocationService_Create_EmptyCode(t *testing.T) {
	svc := NewLocationService(&mockLocationRepo{}, &mockRackRepo{}, &mockZoneRepo{}, &mockWarehouseRepo{}, &mockStock{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, CreateLocationRequest{})
	if err == nil {
		t.Fatal("expected error for empty code")
	}
}

func TestLocationService_List_DefaultPagination(t *testing.T) {
	called := false
	repo := &mockLocationRepo{
		listFn: func(_ context.Context, _ uuid.UUID, page int, perPage int) ([]*domain.StockLocation, int64, error) {
			called = true
			if page != 1 || perPage != 20 {
				t.Errorf("expected page=1,perPage=20, got %d,%d", page, perPage)
			}
			return nil, 0, nil
		},
	}
	svc := NewLocationService(repo, &mockRackRepo{}, &mockZoneRepo{}, &mockWarehouseRepo{}, &mockStock{}, zerolog.Nop())
	_, _, _ = svc.List(whCtx, whTenantID, 0, 0)
	if !called {
		t.Fatal("expected list to be called")
	}
}

func TestLocationService_Update_TrimsCodeAndDeactivates(t *testing.T) {
	id := uuid.New()
	active := false
	code := "  B-02  "
	stored := &domain.StockLocation{ID: id, TenantID: whTenantID, Code: "A-01", IsActive: true}
	repo := &mockLocationRepo{
		getByIDFn: func(_ context.Context, gotID, tenant uuid.UUID) (*domain.StockLocation, error) {
			if gotID != id || tenant != whTenantID {
				t.Fatal("tenant boundary not forwarded")
			}
			return stored, nil
		},
		updateFn: func(_ context.Context, location *domain.StockLocation) error {
			if location.Code != "B-02" || location.IsActive {
				t.Fatal("update was not applied")
			}
			return nil
		},
	}
	svc := NewLocationService(repo, &mockRackRepo{}, &mockZoneRepo{}, &mockWarehouseRepo{}, &mockStock{}, zerolog.Nop())
	updated, err := svc.Update(whCtx, id, whTenantID, UpdateLocationRequest{Code: &code, IsActive: &active})
	if err != nil || updated.Code != "B-02" || updated.IsActive {
		t.Fatalf("unexpected result: %#v, %v", updated, err)
	}
}

func TestLocationService_Update_RejectsEmptyRequest(t *testing.T) {
	svc := NewLocationService(&mockLocationRepo{}, &mockRackRepo{}, &mockZoneRepo{}, &mockWarehouseRepo{}, &mockStock{}, zerolog.Nop())
	if _, err := svc.Update(whCtx, uuid.New(), whTenantID, UpdateLocationRequest{}); err == nil {
		t.Fatal("expected empty update to fail")
	}
}

// ---------------------------------------------------------------------------
// MovementService tests
// ---------------------------------------------------------------------------

func TestMovementService_Create_Success(t *testing.T) {
	called := false
	svc := NewMovementService(&mockMovementRepo{createFn: func(context.Context, *domain.Movement) error { called = true; return nil }}, zerolog.Nop())
	mv, err := svc.Create(whCtx, whTenantID, whUserID, CreateMovementRequest{EquipmentID: uuid.New(), Quantity: 5})
	if err == nil || mv != nil || called {
		t.Fatal("legacy movement claimed or wrote a physical effect")
	}
}

func TestMovementService_Create_MissingEquipmentID(t *testing.T) {
	svc := NewMovementService(&mockMovementRepo{}, zerolog.Nop())
	_, err := svc.Create(whCtx, whTenantID, whUserID, CreateMovementRequest{})
	if err == nil {
		t.Fatal("expected error for missing equipment_id")
	}
}

func TestMovementService_Create_DefaultQuantity(t *testing.T) {
	called := false
	svc := NewMovementService(&mockMovementRepo{createFn: func(context.Context, *domain.Movement) error { called = true; return nil }}, zerolog.Nop())
	mv, err := svc.Create(whCtx, whTenantID, whUserID, CreateMovementRequest{EquipmentID: uuid.New(), Quantity: 5})
	if err == nil || mv != nil || called {
		t.Fatal("legacy movement claimed or wrote a physical effect")
	}
}

// ---------------------------------------------------------------------------
// InventoryCheckService tests
// ---------------------------------------------------------------------------

func TestInventoryCheckService_Create_Success(t *testing.T) {
	svc := NewInventoryCheckService(&mockCheckRepo{}, zerolog.Nop())
	check, err := svc.Create(whCtx, whTenantID, whUserID, CreateInventoryCheckRequest{Notes: "Q4 check"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if check.Status != domain.CheckStatusInProgress {
		t.Errorf("expected status in_progress, got %q", check.Status)
	}
}

func TestInventoryCheckService_Complete_AlreadyDone(t *testing.T) {
	repo := &mockCheckRepo{
		getByIDFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID) (*domain.InventoryCheck, error) {
			return &domain.InventoryCheck{Status: domain.CheckStatusCompleted}, nil
		},
	}
	svc := NewInventoryCheckService(repo, zerolog.Nop())
	_, err := svc.Complete(whCtx, uuid.New(), whTenantID)
	if !errors.Is(err, domain.ErrCheckAlreadyDone) {
		t.Fatalf("expected ErrCheckAlreadyDone, got %v", err)
	}
}

func TestInventoryCheckService_Complete_DiscrepancyCalc(t *testing.T) {
	repo := &mockCheckRepo{
		countExpected: func(_ context.Context, _ uuid.UUID) (int, error) { return 10, nil },
		countFound:    func(_ context.Context, _ uuid.UUID) (int, error) { return 7, nil },
	}
	svc := NewInventoryCheckService(repo, zerolog.Nop())
	check, err := svc.Complete(whCtx, uuid.New(), whTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if check.DiscrepancyCount != 3 {
		t.Errorf("expected discrepancy 3, got %d", check.DiscrepancyCount)
	}
	if check.Status != domain.CheckStatusCompleted {
		t.Errorf("expected status completed, got %q", check.Status)
	}
}

func TestInventoryCheckService_ScanItem_MissingEquipmentID(t *testing.T) {
	svc := NewInventoryCheckService(&mockCheckRepo{}, zerolog.Nop())
	err := svc.ScanItem(whCtx, uuid.New(), whTenantID, ScanItemRequest{})
	if err == nil {
		t.Fatal("expected error for missing equipment_id")
	}
}

func TestInventoryCheckService_ScanItem_CheckAlreadyDone(t *testing.T) {
	repo := &mockCheckRepo{
		getByIDFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID) (*domain.InventoryCheck, error) {
			return &domain.InventoryCheck{Status: domain.CheckStatusCompleted}, nil
		},
	}
	svc := NewInventoryCheckService(repo, zerolog.Nop())
	err := svc.ScanItem(whCtx, uuid.New(), whTenantID, ScanItemRequest{EquipmentID: uuid.New()})
	if !errors.Is(err, domain.ErrCheckAlreadyDone) {
		t.Fatalf("expected ErrCheckAlreadyDone, got %v", err)
	}
}
