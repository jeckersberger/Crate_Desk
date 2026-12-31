package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock: ReportDefinitionRepository
// ---------------------------------------------------------------------------

type mockDefinitionRepo struct {
	createFn  func(ctx context.Context, def *domain.ReportDefinition) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.ReportDefinition, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, filter domain.DefinitionFilter) ([]*domain.ReportDefinition, int64, error)
	updateFn  func(ctx context.Context, def *domain.ReportDefinition) error
}

func (m *mockDefinitionRepo) Create(ctx context.Context, def *domain.ReportDefinition) error {
	if m.createFn != nil {
		return m.createFn(ctx, def)
	}
	return nil
}

func (m *mockDefinitionRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.ReportDefinition, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ReportDefinition{ID: id, TenantID: tenantID, Name: "Test Report"}, nil
}

func (m *mockDefinitionRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.DefinitionFilter) ([]*domain.ReportDefinition, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return []*domain.ReportDefinition{}, 0, nil
}

func (m *mockDefinitionRepo) Update(ctx context.Context, def *domain.ReportDefinition) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, def)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Mock: ReportSnapshotRepository
// ---------------------------------------------------------------------------

type mockSnapshotRepo struct {
	createFn  func(ctx context.Context, snap *domain.ReportSnapshot) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.ReportSnapshot, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, filter domain.SnapshotFilter) ([]*domain.ReportSnapshot, int64, error)
}

func (m *mockSnapshotRepo) Create(ctx context.Context, snap *domain.ReportSnapshot) error {
	if m.createFn != nil {
		return m.createFn(ctx, snap)
	}
	return nil
}

func (m *mockSnapshotRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.ReportSnapshot, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ReportSnapshot{ID: id, TenantID: tenantID, Title: "Snapshot"}, nil
}

func (m *mockSnapshotRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.SnapshotFilter) ([]*domain.ReportSnapshot, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return []*domain.ReportSnapshot{}, 0, nil
}

// ---------------------------------------------------------------------------
// Mock: DashboardWidgetRepository
// ---------------------------------------------------------------------------

type mockWidgetRepo struct {
	createFn  func(ctx context.Context, widget *domain.DashboardWidget) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.DashboardWidget, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, filter domain.WidgetFilter) ([]*domain.DashboardWidget, int64, error)
	updateFn  func(ctx context.Context, widget *domain.DashboardWidget) error
	deleteFn  func(ctx context.Context, id, tenantID uuid.UUID) error
}

func (m *mockWidgetRepo) Create(ctx context.Context, widget *domain.DashboardWidget) error {
	if m.createFn != nil {
		return m.createFn(ctx, widget)
	}
	return nil
}

func (m *mockWidgetRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.DashboardWidget, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.DashboardWidget{ID: id, TenantID: tenantID, Name: "Widget"}, nil
}

func (m *mockWidgetRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.WidgetFilter) ([]*domain.DashboardWidget, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return []*domain.DashboardWidget{}, 0, nil
}

func (m *mockWidgetRepo) Update(ctx context.Context, widget *domain.DashboardWidget) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, widget)
	}
	return nil
}

func (m *mockWidgetRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Mock: KPISnapshotRepository
// ---------------------------------------------------------------------------

type mockKPIRepo struct {
	upsertFn     func(ctx context.Context, snap *domain.KPISnapshot) error
	getLatestFn  func(ctx context.Context, tenantID uuid.UUID) (*domain.KPISnapshot, error)
	getHistoryFn func(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.KPISnapshot, error)
}

func (m *mockKPIRepo) Upsert(ctx context.Context, snap *domain.KPISnapshot) error {
	if m.upsertFn != nil {
		return m.upsertFn(ctx, snap)
	}
	return nil
}

func (m *mockKPIRepo) GetLatest(ctx context.Context, tenantID uuid.UUID) (*domain.KPISnapshot, error) {
	if m.getLatestFn != nil {
		return m.getLatestFn(ctx, tenantID)
	}
	return &domain.KPISnapshot{ID: uuid.New(), TenantID: tenantID, SnapshotDate: "2026-04-13"}, nil
}

func (m *mockKPIRepo) GetHistory(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.KPISnapshot, error) {
	if m.getHistoryFn != nil {
		return m.getHistoryFn(ctx, tenantID, from, to)
	}
	return []*domain.KPISnapshot{}, nil
}
