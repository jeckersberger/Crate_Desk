package httphandler_test

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock Project Repository
// ---------------------------------------------------------------------------

type mockProjectRepo struct {
	shifted        []rental.Requirement
	legacyMaterial bool
	updateErr      error
	mutationMu     sync.Mutex
	mu             sync.Mutex
	projects       map[uuid.UUID]*domain.Project
}

func (m *mockProjectRepo) RequireLegacyMaterialReconciled(context.Context, uuid.UUID, uuid.UUID) error {
	if m.legacyMaterial {
		return apperrors.Wrap(apperrors.ErrConflict, "Alte Materialdaten muessen vor Abschluss abgeglichen werden")
	}
	return nil
}

func (m *mockProjectRepo) WithProjectLock(ctx context.Context, id, tenant uuid.UUID, fn func(context.Context) error) error {
	m.mutationMu.Lock()
	defer m.mutationMu.Unlock()
	if _, err := m.GetByID(ctx, id, tenant); err != nil {
		return err
	}
	return fn(ctx)
}

func newMockProjectRepo() *mockProjectRepo {
	return &mockProjectRepo{projects: make(map[uuid.UUID]*domain.Project)}
}

func (m *mockProjectRepo) Create(_ context.Context, p *domain.Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.projects[p.ID] = p
	return nil
}

func (m *mockProjectRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.projects[id]; ok && p.TenantID == tenantID {
		copy := *p
		return &copy, nil
	}
	return nil, domain.ErrProjectNotFound
}

func (m *mockProjectRepo) List(_ context.Context, tenantID uuid.UUID, filter domain.ProjectFilter) ([]*domain.Project, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.Project
	for _, p := range m.projects {
		if p.TenantID == tenantID {
			result = append(result, p)
		}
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

func (m *mockProjectRepo) Update(_ context.Context, p *domain.Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.updateErr != nil {
		return m.updateErr
	}
	if _, ok := m.projects[p.ID]; !ok {
		return domain.ErrProjectNotFound
	}
	m.projects[p.ID] = p
	return nil
}

func (m *mockProjectRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.projects[id]; ok && p.TenantID == tenantID {
		delete(m.projects, id)
		return nil
	}
	return domain.ErrProjectNotFound
}

func (m *mockProjectRepo) UpdateStatus(_ context.Context, id, tenantID uuid.UUID, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.projects[id]; ok && p.TenantID == tenantID {
		p.Status = status
		return nil
	}
	return domain.ErrProjectNotFound
}

func (m *mockProjectRepo) Search(_ context.Context, tenantID uuid.UUID, _ string, page, perPage int) ([]*domain.Project, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.Project
	for _, p := range m.projects {
		if p.TenantID == tenantID {
			result = append(result, p)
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

func (m *mockProjectRepo) GetByDateRange(_ context.Context, tenantID uuid.UUID, _, _ time.Time) ([]*domain.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.Project
	for _, p := range m.projects {
		if p.TenantID == tenantID {
			result = append(result, p)
		}
	}
	return result, nil
}

// seed adds a project directly.
func (m *mockProjectRepo) seed(p *domain.Project) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.projects[p.ID] = p
}

// ---------------------------------------------------------------------------
// Mock Project Equipment Repository
// ---------------------------------------------------------------------------

type mockProjectEquipmentRepo struct {
	mu    sync.Mutex
	items map[uuid.UUID]*domain.ProjectEquipment
}

func newMockProjectEquipmentRepo() *mockProjectEquipmentRepo {
	return &mockProjectEquipmentRepo{items: make(map[uuid.UUID]*domain.ProjectEquipment)}
}

func (m *mockProjectEquipmentRepo) Add(_ context.Context, pe *domain.ProjectEquipment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[pe.ID] = pe
	return nil
}

func (m *mockProjectEquipmentRepo) Remove(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[id]; ok {
		delete(m.items, id)
		return nil
	}
	return fmt.Errorf("not found")
}

func (m *mockProjectEquipmentRepo) ListByProject(_ context.Context, projectID uuid.UUID) ([]*domain.ProjectEquipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.ProjectEquipment
	for _, pe := range m.items {
		if pe.ProjectID == projectID {
			result = append(result, pe)
		}
	}
	return result, nil
}

func (m *mockProjectEquipmentRepo) GetByID(_ context.Context, id uuid.UUID) (*domain.ProjectEquipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pe, ok := m.items[id]; ok {
		return pe, nil
	}
	return nil, fmt.Errorf("not found")
}

// ---------------------------------------------------------------------------
// Mock Packlist Repository
// ---------------------------------------------------------------------------

type mockPacklistRepo struct {
	operations map[string]*domain.PackingOperation
	saveErr    error
	mu         sync.Mutex
	lists      map[uuid.UUID]*domain.Packlist
	items      map[uuid.UUID]*domain.PacklistItem
	summary    *domain.PacklistSummary
}

func newMockPacklistRepo() *mockPacklistRepo {
	return &mockPacklistRepo{
		lists: make(map[uuid.UUID]*domain.Packlist),
		items: make(map[uuid.UUID]*domain.PacklistItem),
	}
}

func (m *mockPacklistRepo) Create(_ context.Context, pl *domain.Packlist) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lists[pl.ID] = pl
	return nil
}

func (m *mockPacklistRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Packlist, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pl, ok := m.lists[id]; ok && pl.TenantID == tenantID {
		copy := *pl
		return &copy, nil
	}
	return nil, domain.ErrPacklistNotFound
}

func (m *mockPacklistRepo) ListByProject(_ context.Context, projectID, tenantID uuid.UUID) ([]*domain.Packlist, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.Packlist
	for _, pl := range m.lists {
		if pl.ProjectID == projectID && pl.TenantID == tenantID {
			result = append(result, pl)
		}
	}
	return result, nil
}

func (m *mockPacklistRepo) List(_ context.Context, tenantID uuid.UUID) ([]*domain.Packlist, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.Packlist
	for _, pl := range m.lists {
		if pl.TenantID == tenantID {
			result = append(result, pl)
		}
	}
	return result, nil
}

func (m *mockPacklistRepo) UpdateStatus(_ context.Context, id, tenantID uuid.UUID, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pl, ok := m.lists[id]; ok && pl.TenantID == tenantID {
		pl.Status = status
		return nil
	}
	return domain.ErrPacklistNotFound
}

func (m *mockPacklistRepo) AddItem(_ context.Context, item *domain.PacklistItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[item.ID] = item
	return nil
}

func (m *mockPacklistRepo) GetItems(_ context.Context, packlistID, _ uuid.UUID) ([]*domain.PacklistItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.PacklistItem
	for _, it := range m.items {
		if it.PacklistID == packlistID {
			result = append(result, it)
		}
	}
	return result, nil
}

func (m *mockPacklistRepo) GetItemByID(_ context.Context, itemID, _ uuid.UUID) (*domain.PacklistItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if it, ok := m.items[itemID]; ok {
		return it, nil
	}
	return nil, domain.ErrPacklistItemNotFound
}

func (m *mockPacklistRepo) UpdateItemStatus(_ context.Context, itemID, _ uuid.UUID, status string, damaged bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if it, ok := m.items[itemID]; ok {
		it.Status = status
		it.Damaged = damaged
		return nil
	}
	return domain.ErrPacklistItemNotFound
}

func (m *mockPacklistRepo) BulkUpdateItemStatus(_ context.Context, itemIDs []uuid.UUID, _ uuid.UUID, status string, damaged bool) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, id := range itemIDs {
		if it, ok := m.items[id]; ok {
			it.Status = status
			it.Damaged = damaged
			count++
		}
	}
	return count, nil
}

func (m *mockPacklistRepo) GetSummary(_ context.Context, _, _ uuid.UUID) (*domain.PacklistSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.summary != nil {
		return m.summary, nil
	}
	return &domain.PacklistSummary{Total: 0}, nil
}

func (m *mockPacklistRepo) UpdateItemPacked(_ context.Context, itemID uuid.UUID, qty int, packedBy *uuid.UUID, _ uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if it, ok := m.items[itemID]; ok {
		it.QuantityPacked = qty
		it.PackedBy = packedBy
		now := time.Now()
		it.PackedAt = &now
		return nil
	}
	return domain.ErrPacklistItemNotFound
}

func (m *mockPacklistRepo) UpdateItemReturned(_ context.Context, itemID uuid.UUID, qty int, _ uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if it, ok := m.items[itemID]; ok {
		it.QuantityReturned = qty
		return nil
	}
	return domain.ErrPacklistItemNotFound
}

// seed helpers

func (m *mockPacklistRepo) seedPacklist(pl *domain.Packlist) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lists[pl.ID] = pl
}

func (m *mockPacklistRepo) seedItem(it *domain.PacklistItem) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[it.ID] = it
}

// ---------------------------------------------------------------------------
// Mock Reservation Repository
// ---------------------------------------------------------------------------

type mockReservationRepo struct {
	operations   map[string]*domain.ReservationOperation
	saveErr      error
	mu           sync.Mutex
	reservations map[uuid.UUID]*domain.Reservation
}

func newMockReservationRepo() *mockReservationRepo {
	return &mockReservationRepo{reservations: make(map[uuid.UUID]*domain.Reservation)}
}

func (m *mockReservationRepo) Create(_ context.Context, r *domain.Reservation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reservations[r.ID] = r
	return nil
}

func (m *mockReservationRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Reservation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.reservations[id]; ok && r.TenantID == tenantID {
		return r, nil
	}
	return nil, domain.ErrReservationNotFound
}

func (m *mockReservationRepo) List(_ context.Context, tenantID uuid.UUID, project, equipment *uuid.UUID) ([]*domain.Reservation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*domain.Reservation
	for _, r := range m.reservations {
		if r.TenantID == tenantID && (project == nil || r.ProjectID == *project) && (equipment == nil || r.EquipmentID == *equipment) {
			result = append(result, r)
		}
	}
	return result, nil
}

func (m *mockReservationRepo) ListByEquipmentAndDateRange(_ context.Context, _ uuid.UUID, _, _ time.Time) ([]*domain.Reservation, error) {
	return nil, nil
}

func (m *mockReservationRepo) UpdateStatus(_ context.Context, id, tenantID uuid.UUID, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.reservations[id]; ok && r.TenantID == tenantID {
		r.Status = status
		return nil
	}
	return domain.ErrReservationNotFound
}
