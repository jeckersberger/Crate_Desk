package application

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockReportDefRepo struct {
	createFn  func(ctx context.Context, d *domain.ReportDefinition) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ReportDefinition, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.DefinitionFilter) ([]*domain.ReportDefinition, int64, error)
	updateFn  func(ctx context.Context, d *domain.ReportDefinition) error
}

func (m *mockReportDefRepo) Create(ctx context.Context, d *domain.ReportDefinition) error {
	if m.createFn != nil {
		return m.createFn(ctx, d)
	}
	return nil
}
func (m *mockReportDefRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ReportDefinition, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ReportDefinition{ID: id, TenantID: tenantID, Name: "Test"}, nil
}
func (m *mockReportDefRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.DefinitionFilter) ([]*domain.ReportDefinition, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockReportDefRepo) Update(ctx context.Context, d *domain.ReportDefinition) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, d)
	}
	return nil
}

type mockSnapshotRepo struct {
	createFn  func(ctx context.Context, s *domain.ReportSnapshot) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ReportSnapshot, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.SnapshotFilter) ([]*domain.ReportSnapshot, int64, error)
}

func (m *mockSnapshotRepo) Create(ctx context.Context, s *domain.ReportSnapshot) error {
	if m.createFn != nil {
		return m.createFn(ctx, s)
	}
	return nil
}
func (m *mockSnapshotRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.ReportSnapshot, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.ReportSnapshot{ID: id, TenantID: tenantID}, nil
}
func (m *mockSnapshotRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.SnapshotFilter) ([]*domain.ReportSnapshot, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}

type mockWidgetRepo struct {
	createFn  func(ctx context.Context, w *domain.DashboardWidget) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.DashboardWidget, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.WidgetFilter) ([]*domain.DashboardWidget, int64, error)
	updateFn  func(ctx context.Context, w *domain.DashboardWidget) error
	deleteFn  func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}

func (m *mockWidgetRepo) Create(ctx context.Context, w *domain.DashboardWidget) error {
	if m.createFn != nil {
		return m.createFn(ctx, w)
	}
	return nil
}
func (m *mockWidgetRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.DashboardWidget, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.DashboardWidget{ID: id, TenantID: tenantID, Name: "Test"}, nil
}
func (m *mockWidgetRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.WidgetFilter) ([]*domain.DashboardWidget, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockWidgetRepo) Update(ctx context.Context, w *domain.DashboardWidget) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, w)
	}
	return nil
}
func (m *mockWidgetRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

type mockKPIRepo struct {
	upsertFn     func(ctx context.Context, s *domain.KPISnapshot) error
	getLatestFn  func(ctx context.Context, tenantID uuid.UUID) (*domain.KPISnapshot, error)
	getHistoryFn func(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.KPISnapshot, error)
}

func (m *mockKPIRepo) Upsert(ctx context.Context, s *domain.KPISnapshot) error {
	if m.upsertFn != nil {
		return m.upsertFn(ctx, s)
	}
	return nil
}
func (m *mockKPIRepo) GetLatest(ctx context.Context, tenantID uuid.UUID) (*domain.KPISnapshot, error) {
	if m.getLatestFn != nil {
		return m.getLatestFn(ctx, tenantID)
	}
	return &domain.KPISnapshot{TenantID: tenantID}, nil
}
func (m *mockKPIRepo) GetHistory(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.KPISnapshot, error) {
	if m.getHistoryFn != nil {
		return m.getHistoryFn(ctx, tenantID, from, to)
	}
	return nil, nil
}

var (
	rptTenantID = uuid.New()
	rptUserID   = uuid.New()
	rptCtx      = context.Background()
)

func TestReportDefinitionService_Create_Success(t *testing.T) {
	svc := NewDefinitionService(&mockReportDefRepo{}, zerolog.Nop())
	d, err := svc.Create(rptCtx, rptTenantID, rptUserID, CreateDefinitionRequest{Name: "Monthly Revenue", Type: "revenue"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if d.Name != "Monthly Revenue" {
		t.Errorf("expected name 'Monthly Revenue', got %q", d.Name)
	}
}

func TestReportDefinitionService_Create_EmptyName(t *testing.T) {
	svc := NewDefinitionService(&mockReportDefRepo{}, zerolog.Nop())
	_, err := svc.Create(rptCtx, rptTenantID, rptUserID, CreateDefinitionRequest{Type: "revenue"})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestWidgetService_Create_Success(t *testing.T) {
	svc := NewWidgetService(&mockWidgetRepo{}, zerolog.Nop())
	w, err := svc.Create(rptCtx, rptTenantID, rptUserID, CreateWidgetRequest{Name: "Revenue Chart", Type: "chart"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if w.Name != "Revenue Chart" {
		t.Errorf("expected name 'Revenue Chart', got %q", w.Name)
	}
}

func TestWidgetService_Create_EmptyName(t *testing.T) {
	svc := NewWidgetService(&mockWidgetRepo{}, zerolog.Nop())
	_, err := svc.Create(rptCtx, rptTenantID, rptUserID, CreateWidgetRequest{Type: "chart"})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestSnapshotService_Generate_Success(t *testing.T) {
	svc := NewSnapshotService(&mockSnapshotRepo{}, &mockReportDefRepo{}, zerolog.Nop())
	defID := uuid.New()
	s, err := svc.Generate(rptCtx, defID, rptTenantID, rptUserID, GenerateSnapshotRequest{
		Title: "June Report",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if s.Title != "June Report" {
		t.Errorf("expected title 'June Report', got %q", s.Title)
	}
}

func TestKPIService_GetLatest(t *testing.T) {
	svc := NewKPIService(&mockKPIRepo{}, nil, zerolog.Nop())
	snap, err := svc.GetLatest(rptCtx, rptTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if snap == nil {
		t.Fatal("expected non-nil snapshot")
	}
}
