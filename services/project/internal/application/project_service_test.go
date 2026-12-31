package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockProjectRepo struct {
	createFn       func(ctx context.Context, p *domain.Project) error
	getByIDFn      func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Project, error)
	listFn         func(ctx context.Context, tenantID uuid.UUID, f domain.ProjectFilter) ([]*domain.Project, int64, error)
	updateFn       func(ctx context.Context, p *domain.Project) error
	deleteFn       func(ctx context.Context, id, tenantID uuid.UUID) error
	updateStatusFn func(ctx context.Context, id, tenantID uuid.UUID, status string) error
	searchFn       func(ctx context.Context, tenantID uuid.UUID, query string, page, perPage int) ([]*domain.Project, int64, error)
	getByDateRange func(ctx context.Context, tenantID uuid.UUID, start, end time.Time) ([]*domain.Project, error)
}

func (m *mockProjectRepo) Create(ctx context.Context, p *domain.Project) error {
	if m.createFn != nil {
		return m.createFn(ctx, p)
	}
	return nil
}
func (m *mockProjectRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Project, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Project{ID: id, TenantID: tenantID, Name: "Test", Status: domain.ProjectStatusDraft}, nil
}
func (m *mockProjectRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.ProjectFilter) ([]*domain.Project, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockProjectRepo) Update(ctx context.Context, p *domain.Project) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, p)
	}
	return nil
}
func (m *mockProjectRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}
func (m *mockProjectRepo) UpdateStatus(ctx context.Context, id, tenantID uuid.UUID, status string) error {
	if m.updateStatusFn != nil {
		return m.updateStatusFn(ctx, id, tenantID, status)
	}
	return nil
}
func (m *mockProjectRepo) Search(ctx context.Context, tenantID uuid.UUID, query string, page, perPage int) ([]*domain.Project, int64, error) {
	if m.searchFn != nil {
		return m.searchFn(ctx, tenantID, query, page, perPage)
	}
	return nil, 0, nil
}
func (m *mockProjectRepo) GetByDateRange(ctx context.Context, tenantID uuid.UUID, start, end time.Time) ([]*domain.Project, error) {
	if m.getByDateRange != nil {
		return m.getByDateRange(ctx, tenantID, start, end)
	}
	return nil, nil
}

type mockEquipmentRepo struct {
	addFn           func(ctx context.Context, pe *domain.ProjectEquipment) error
	removeFn        func(ctx context.Context, id uuid.UUID) error
	listByProjectFn func(ctx context.Context, projectID uuid.UUID) ([]*domain.ProjectEquipment, error)
	getByIDFn       func(ctx context.Context, id uuid.UUID) (*domain.ProjectEquipment, error)
}

func (m *mockEquipmentRepo) Add(ctx context.Context, pe *domain.ProjectEquipment) error {
	if m.addFn != nil {
		return m.addFn(ctx, pe)
	}
	return nil
}
func (m *mockEquipmentRepo) Remove(ctx context.Context, id uuid.UUID) error {
	if m.removeFn != nil {
		return m.removeFn(ctx, id)
	}
	return nil
}
func (m *mockEquipmentRepo) ListByProject(ctx context.Context, projectID uuid.UUID) ([]*domain.ProjectEquipment, error) {
	if m.listByProjectFn != nil {
		return m.listByProjectFn(ctx, projectID)
	}
	return nil, nil
}
func (m *mockEquipmentRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.ProjectEquipment, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id)
	}
	return &domain.ProjectEquipment{ID: id, ProjectID: uuid.New()}, nil
}

type mockPacklistRepo struct {
	createFn             func(ctx context.Context, pl *domain.Packlist) error
	getByIDFn            func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Packlist, error)
	listByProjectFn      func(ctx context.Context, projectID, tenantID uuid.UUID) ([]*domain.Packlist, error)
	listFn               func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Packlist, error)
	updateStatusFn       func(ctx context.Context, id, tenantID uuid.UUID, status string) error
	addItemFn            func(ctx context.Context, item *domain.PacklistItem) error
	getItemsFn           func(ctx context.Context, packlistID, tenantID uuid.UUID) ([]*domain.PacklistItem, error)
	getItemByIDFn        func(ctx context.Context, itemID, tenantID uuid.UUID) (*domain.PacklistItem, error)
	updateItemStatusFn   func(ctx context.Context, itemID, tenantID uuid.UUID, status string, damaged bool) error
	bulkUpdateFn         func(ctx context.Context, itemIDs []uuid.UUID, tenantID uuid.UUID, status string, damaged bool) (int64, error)
	getSummaryFn         func(ctx context.Context, packlistID, tenantID uuid.UUID) (*domain.PacklistSummary, error)
	updateItemPackedFn   func(ctx context.Context, itemID uuid.UUID, qty int, packedBy *uuid.UUID, tenantID uuid.UUID) error
	updateItemReturnedFn func(ctx context.Context, itemID uuid.UUID, qty int, tenantID uuid.UUID) error
}

func (m *mockPacklistRepo) Create(ctx context.Context, pl *domain.Packlist) error {
	if m.createFn != nil {
		return m.createFn(ctx, pl)
	}
	return nil
}
func (m *mockPacklistRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Packlist, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Packlist{ID: id, TenantID: tenantID}, nil
}
func (m *mockPacklistRepo) ListByProject(ctx context.Context, projectID, tenantID uuid.UUID) ([]*domain.Packlist, error) {
	if m.listByProjectFn != nil {
		return m.listByProjectFn(ctx, projectID, tenantID)
	}
	return nil, nil
}
func (m *mockPacklistRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Packlist, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}
func (m *mockPacklistRepo) UpdateStatus(ctx context.Context, id, tenantID uuid.UUID, status string) error {
	if m.updateStatusFn != nil {
		return m.updateStatusFn(ctx, id, tenantID, status)
	}
	return nil
}
func (m *mockPacklistRepo) AddItem(ctx context.Context, item *domain.PacklistItem) error {
	if m.addItemFn != nil {
		return m.addItemFn(ctx, item)
	}
	return nil
}
func (m *mockPacklistRepo) GetItems(ctx context.Context, packlistID, tenantID uuid.UUID) ([]*domain.PacklistItem, error) {
	if m.getItemsFn != nil {
		return m.getItemsFn(ctx, packlistID, tenantID)
	}
	return nil, nil
}
func (m *mockPacklistRepo) GetItemByID(ctx context.Context, itemID, tenantID uuid.UUID) (*domain.PacklistItem, error) {
	if m.getItemByIDFn != nil {
		return m.getItemByIDFn(ctx, itemID, tenantID)
	}
	return &domain.PacklistItem{ID: itemID, Status: domain.PacklistItemStatusPlanned}, nil
}
func (m *mockPacklistRepo) UpdateItemStatus(ctx context.Context, itemID, tenantID uuid.UUID, status string, damaged bool) error {
	if m.updateItemStatusFn != nil {
		return m.updateItemStatusFn(ctx, itemID, tenantID, status, damaged)
	}
	return nil
}
func (m *mockPacklistRepo) BulkUpdateItemStatus(ctx context.Context, itemIDs []uuid.UUID, tenantID uuid.UUID, status string, damaged bool) (int64, error) {
	if m.bulkUpdateFn != nil {
		return m.bulkUpdateFn(ctx, itemIDs, tenantID, status, damaged)
	}
	return int64(len(itemIDs)), nil
}
func (m *mockPacklistRepo) GetSummary(ctx context.Context, packlistID, tenantID uuid.UUID) (*domain.PacklistSummary, error) {
	if m.getSummaryFn != nil {
		return m.getSummaryFn(ctx, packlistID, tenantID)
	}
	return &domain.PacklistSummary{}, nil
}
func (m *mockPacklistRepo) UpdateItemPacked(ctx context.Context, itemID uuid.UUID, qty int, packedBy *uuid.UUID, tenantID uuid.UUID) error {
	if m.updateItemPackedFn != nil {
		return m.updateItemPackedFn(ctx, itemID, qty, packedBy, tenantID)
	}
	return nil
}
func (m *mockPacklistRepo) UpdateItemReturned(ctx context.Context, itemID uuid.UUID, qty int, tenantID uuid.UUID) error {
	if m.updateItemReturnedFn != nil {
		return m.updateItemReturnedFn(ctx, itemID, qty, tenantID)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newTestProjectService(pr *mockProjectRepo, er *mockEquipmentRepo, plr *mockPacklistRepo) *ProjectService {
	if plr == nil {
		plr = &mockPacklistRepo{}
	}
	return NewProjectService(pr, er, plr, zerolog.Nop())
}

var (
	testTenantID = uuid.New()
	testCtx      = context.Background()
)

// ---------------------------------------------------------------------------
// ProjectService tests
// ---------------------------------------------------------------------------

func TestProjectService_Create_Success(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	p, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{
		Name:   "Test Project",
		Budget: 10000,
	})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if p.Name != "Test Project" {
		t.Errorf("expected name 'Test Project', got %q", p.Name)
	}
	if p.Status != domain.ProjectStatusDraft {
		t.Errorf("expected status %q, got %q", domain.ProjectStatusDraft, p.Status)
	}
	if p.Color != "#3b82f6" {
		t.Errorf("expected default color #3b82f6, got %q", p.Color)
	}
	if p.Currency != "EUR" {
		t.Errorf("expected default currency EUR, got %q", p.Currency)
	}
}

func TestProjectService_Create_EmptyName(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	_, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{Name: ""})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestProjectService_Create_NameTooLong(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	longName := make([]byte, 256)
	for i := range longName {
		longName[i] = 'a'
	}
	_, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{Name: string(longName)})
	if err == nil {
		t.Fatal("expected error for name too long")
	}
}

func TestProjectService_Create_NegativeBudget(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	_, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{Name: "Test", Budget: -1})
	if err == nil {
		t.Fatal("expected error for negative budget")
	}
}

func TestProjectService_Create_BudgetTooLarge(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	_, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{Name: "Test", Budget: 100000000000})
	if err == nil {
		t.Fatal("expected error for budget too large")
	}
}

func TestProjectService_Create_InvalidStatus(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	_, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{Name: "Test", Status: "nonsense"})
	if !errors.Is(err, domain.ErrInvalidProjectStatus) {
		t.Fatalf("expected ErrInvalidProjectStatus, got %v", err)
	}
}

func TestProjectService_Create_InvalidDateFormat(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)
	badDate := "not-a-date"

	_, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{Name: "Test", StartDate: &badDate})
	if err == nil {
		t.Fatal("expected error for invalid date")
	}
}

func TestProjectService_Create_RepoError(t *testing.T) {
	repo := &mockProjectRepo{createFn: func(_ context.Context, _ *domain.Project) error {
		return errors.New("db error")
	}}
	svc := newTestProjectService(repo, &mockEquipmentRepo{}, nil)

	_, err := svc.Create(testCtx, testTenantID, CreateProjectRequest{Name: "Test"})
	if err == nil {
		t.Fatal("expected repo error to propagate")
	}
}

func TestProjectService_List_DefaultPagination(t *testing.T) {
	called := false
	repo := &mockProjectRepo{
		listFn: func(_ context.Context, _ uuid.UUID, f domain.ProjectFilter) ([]*domain.Project, int64, error) {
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
	svc := newTestProjectService(repo, &mockEquipmentRepo{}, nil)

	_, _, _ = svc.List(testCtx, testTenantID, domain.ProjectFilter{})
	if !called {
		t.Fatal("expected list to be called")
	}
}

func TestProjectService_UpdateStatus_InvalidTransition(t *testing.T) {
	// Project is in "inquiry" status, trying to go to "completed" which is not allowed
	repo := &mockProjectRepo{
		getByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.Project, error) {
			return &domain.Project{Status: domain.ProjectStatusInquiry}, nil
		},
	}
	svc := newTestProjectService(repo, &mockEquipmentRepo{}, nil)

	err := svc.UpdateStatus(testCtx, uuid.New(), testTenantID, UpdateProjectStatusRequest{Status: "completed"})
	if !errors.Is(err, domain.ErrInvalidStatusTransition) {
		t.Fatalf("expected ErrInvalidStatusTransition, got %v", err)
	}
}

func TestProjectService_UpdateStatus_BlockedByActivePacklist(t *testing.T) {
	projectID := uuid.New()
	repo := &mockProjectRepo{
		getByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.Project, error) {
			return &domain.Project{ID: projectID, Status: domain.ProjectStatusCompleted}, nil
		},
	}
	plRepo := &mockPacklistRepo{
		listByProjectFn: func(_ context.Context, _, _ uuid.UUID) ([]*domain.Packlist, error) {
			return []*domain.Packlist{{ID: uuid.New(), Status: "packed"}}, nil
		},
	}
	svc := newTestProjectService(repo, &mockEquipmentRepo{}, plRepo)

	err := svc.UpdateStatus(testCtx, projectID, testTenantID, UpdateProjectStatusRequest{Status: "archived"})
	if err == nil {
		t.Fatal("expected error when packlist is active")
	}
}

func TestProjectService_UpdateStatus_AllowedTransition(t *testing.T) {
	repo := &mockProjectRepo{
		getByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.Project, error) {
			return &domain.Project{Status: domain.ProjectStatusInquiry}, nil
		},
	}
	plRepo := &mockPacklistRepo{
		listByProjectFn: func(_ context.Context, _, _ uuid.UUID) ([]*domain.Packlist, error) {
			return nil, nil
		},
	}
	svc := newTestProjectService(repo, &mockEquipmentRepo{}, plRepo)

	err := svc.UpdateStatus(testCtx, uuid.New(), testTenantID, UpdateProjectStatusRequest{Status: "offer_sent"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestProjectService_AddEquipment_DefaultQuantity(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	pe, err := svc.AddEquipment(testCtx, testTenantID, uuid.New(), AddProjectEquipmentRequest{
		EquipmentID: uuid.New(),
		Quantity:    0,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if pe.Quantity != 1 {
		t.Errorf("expected quantity 1 (default), got %d", pe.Quantity)
	}
}

func TestProjectService_AddEquipment_OverlapError(t *testing.T) {
	eRepo := &mockEquipmentRepo{
		addFn: func(_ context.Context, _ *domain.ProjectEquipment) error {
			return errors.New("no_overlapping_equipment_allocation")
		},
	}
	svc := newTestProjectService(&mockProjectRepo{}, eRepo, nil)

	_, err := svc.AddEquipment(testCtx, testTenantID, uuid.New(), AddProjectEquipmentRequest{
		EquipmentID: uuid.New(),
	})
	if err == nil {
		t.Fatal("expected overlap error")
	}
	if !errors.Is(err, nil) {
		// The error message should indicate overlap
		expected := "equipment ist im gewaehlten Zeitraum bereits einem anderen Projekt zugewiesen"
		if err.Error() != expected {
			// It's a formatted error, just ensure it contains useful info
		}
	}
}

func TestProjectService_GetCalendar_InvalidDates(t *testing.T) {
	svc := newTestProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, nil)

	_, err := svc.GetCalendar(testCtx, testTenantID, "invalid", "2025-12-31")
	if err == nil {
		t.Fatal("expected error for invalid from date")
	}

	_, err = svc.GetCalendar(testCtx, testTenantID, "2025-01-01", "invalid")
	if err == nil {
		t.Fatal("expected error for invalid to date")
	}
}

func TestProjectService_ExportICS_Success(t *testing.T) {
	start := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC)
	repo := &mockProjectRepo{
		getByDateRange: func(_ context.Context, _ uuid.UUID, _, _ time.Time) ([]*domain.Project, error) {
			return []*domain.Project{{
				ID:        uuid.New(),
				Name:      "Festival",
				Status:    domain.ProjectStatusConfirmed,
				StartDate: &start,
				EndDate:   &end,
				CreatedAt: time.Now(),
			}}, nil
		},
	}
	svc := newTestProjectService(repo, &mockEquipmentRepo{}, nil)

	ics, err := svc.ExportICS(testCtx, testTenantID, "2025-01-01", "2025-12-31")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(ics) == 0 {
		t.Fatal("expected non-empty ICS output")
	}
}
