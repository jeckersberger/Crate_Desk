package application

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

type mockVehicleRepo struct {
	createFn  func(ctx context.Context, v *domain.Vehicle) error
	listFn    func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Vehicle, error)
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Vehicle, error)
	updateFn  func(ctx context.Context, v *domain.Vehicle) error
	deleteFn  func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}

func (m *mockVehicleRepo) Create(ctx context.Context, v *domain.Vehicle) error {
	if m.createFn != nil {
		return m.createFn(ctx, v)
	}
	return nil
}
func (m *mockVehicleRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Vehicle, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}
func (m *mockVehicleRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Vehicle, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Vehicle{ID: id, TenantID: tenantID, Name: "Van", PayloadKg: 1000, VolumeM3: 10}, nil
}
func (m *mockVehicleRepo) Update(ctx context.Context, v *domain.Vehicle) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, v)
	}
	return nil
}
func (m *mockVehicleRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

type mockOrderRepo struct {
	booked    bool
	count     int
	createFn  func(ctx context.Context, o *domain.TransportOrder) error
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.TransportOrderFilter) ([]*domain.TransportOrder, int64, error)
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.TransportOrder, error)
	updateFn  func(ctx context.Context, o *domain.TransportOrder) error
}

func (m *mockOrderRepo) Create(ctx context.Context, o *domain.TransportOrder) error {
	if m.createFn != nil {
		return m.createFn(ctx, o)
	}
	return nil
}
func (m *mockOrderRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.TransportOrderFilter) ([]*domain.TransportOrder, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockOrderRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.TransportOrder, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	vid := uuid.New()
	return &domain.TransportOrder{ID: id, TenantID: tenantID, Status: domain.StatusPlanned, VehicleID: &vid}, nil
}
func (m *mockOrderRepo) Update(ctx context.Context, o *domain.TransportOrder) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, o)
	}
	return nil
}

func (m *mockVehicleRepo) Lock(_ context.Context, _, _ uuid.UUID) error { return nil }
func (m *mockOrderRepo) Lock(_ context.Context, _, _ uuid.UUID) error   { return nil }
func (m *mockOrderRepo) VehicleBooked(_ context.Context, _, _, _ uuid.UUID, _, _ time.Time) (bool, error) {
	return m.booked, nil
}
func (m *mockOrderRepo) CountByVehicle(_ context.Context, _, _, _ uuid.UUID, _ []string) (int, error) {
	return m.count, nil
}
func (m *mockOrderRepo) Summary(_ context.Context, _ uuid.UUID, _, _ time.Time) (*domain.OrderSummary, error) {
	return &domain.OrderSummary{}, nil
}

type mockItemRepo struct {
	createFn      func(ctx context.Context, item *domain.TransportItem) error
	listByOrderFn func(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportItem, error)
}

func (m *mockItemRepo) Create(ctx context.Context, item *domain.TransportItem) error {
	if m.createFn != nil {
		return m.createFn(ctx, item)
	}
	return nil
}
func (m *mockItemRepo) Update(_ context.Context, _ *domain.TransportItem) error { return nil }
func (m *mockItemRepo) Delete(_ context.Context, _, _, _ uuid.UUID) error       { return nil }
func (m *mockItemRepo) LoadedElsewhere(context.Context, *domain.TransportOrder) (map[uuid.UUID]int, error) {
	return nil, nil
}
func (m *mockItemRepo) ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportItem, error) {
	if m.listByOrderFn != nil {
		return m.listByOrderFn(ctx, orderID, tenantID)
	}
	return nil, nil
}

type mockCostRepo struct {
	createFn      func(ctx context.Context, cost *domain.TransportCost) error
	listByOrderFn func(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportCost, error)
}

func (m *mockCostRepo) Create(ctx context.Context, cost *domain.TransportCost) error {
	if m.createFn != nil {
		return m.createFn(ctx, cost)
	}
	return nil
}
func (m *mockCostRepo) Delete(_ context.Context, _, _, _ uuid.UUID) error { return nil }
func (m *mockCostRepo) ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportCost, error) {
	if m.listByOrderFn != nil {
		return m.listByOrderFn(ctx, orderID, tenantID)
	}
	return nil, nil
}

type mockEventRepo struct{ events []*domain.OrderEvent }

func (m *mockEventRepo) Create(_ context.Context, e *domain.OrderEvent) error {
	m.events = append(m.events, e)
	return nil
}
func (m *mockEventRepo) ListByOrder(_ context.Context, _, _ uuid.UUID) ([]*domain.OrderEvent, error) {
	return m.events, nil
}

type mockProofRepo struct{ stored *domain.DeliveryProof }

func (m *mockProofRepo) Create(_ context.Context, p *domain.DeliveryProof) error {
	m.stored = p
	return nil
}
func (m *mockProofRepo) GetByOrder(_ context.Context, _, _ uuid.UUID) (*domain.DeliveryProof, error) {
	if m.stored == nil {
		return nil, domain.ErrProofNotFound
	}
	return m.stored, nil
}

type mockTx struct{}

func (mockTx) WithinTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
