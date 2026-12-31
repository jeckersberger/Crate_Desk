package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockCustomerRepo struct {
	createFn  func(ctx context.Context, c *domain.Customer) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Customer, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, filter domain.CustomerFilter) ([]*domain.Customer, int64, error)
	updateFn  func(ctx context.Context, c *domain.Customer) error
	deleteFn  func(ctx context.Context, id, tenantID uuid.UUID) error
	searchFn  func(ctx context.Context, tenantID uuid.UUID, query string, page, perPage int) ([]*domain.Customer, int64, error)
}

func (m *mockCustomerRepo) Create(ctx context.Context, c *domain.Customer) error {
	if m.createFn != nil {
		return m.createFn(ctx, c)
	}
	return nil
}
func (m *mockCustomerRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Customer, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Customer{ID: id, TenantID: tenantID, CompanyName: "Test GmbH"}, nil
}
func (m *mockCustomerRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.CustomerFilter) ([]*domain.Customer, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, filter)
	}
	return nil, 0, nil
}
func (m *mockCustomerRepo) Update(ctx context.Context, c *domain.Customer) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, c)
	}
	return nil
}
func (m *mockCustomerRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}
func (m *mockCustomerRepo) Search(ctx context.Context, tenantID uuid.UUID, query string, page, perPage int) ([]*domain.Customer, int64, error) {
	if m.searchFn != nil {
		return m.searchFn(ctx, tenantID, query, page, perPage)
	}
	return nil, 0, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

var (
	custTenantID = uuid.New()
	custCtx      = context.Background()
)

func newTestCustomerService(cr *mockCustomerRepo) *CustomerService {
	return NewCustomerService(cr, zerolog.Nop())
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestCustomerService_Create_Success(t *testing.T) {
	svc := newTestCustomerService(&mockCustomerRepo{})

	c, err := svc.Create(custCtx, custTenantID, CreateCustomerRequest{
		CompanyName: "Acme GmbH",
		Email:       "info@acme.de",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if c.CompanyName != "Acme GmbH" {
		t.Errorf("expected company name 'Acme GmbH', got %q", c.CompanyName)
	}
	if !c.IsActive {
		t.Error("expected customer to be active by default")
	}
}

func TestCustomerService_Create_EmptyName(t *testing.T) {
	svc := newTestCustomerService(&mockCustomerRepo{})

	_, err := svc.Create(custCtx, custTenantID, CreateCustomerRequest{})
	if err == nil {
		t.Fatal("expected error for empty company name")
	}
}

func TestCustomerService_Create_RepoError(t *testing.T) {
	repo := &mockCustomerRepo{
		createFn: func(_ context.Context, _ *domain.Customer) error {
			return errors.New("db error")
		},
	}
	svc := newTestCustomerService(repo)

	_, err := svc.Create(custCtx, custTenantID, CreateCustomerRequest{CompanyName: "Test"})
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

func TestCustomerService_Update_Success(t *testing.T) {
	svc := newTestCustomerService(&mockCustomerRepo{})
	newName := "Updated GmbH"

	c, err := svc.Update(custCtx, uuid.New(), custTenantID, UpdateCustomerRequest{
		CompanyName: &newName,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if c.CompanyName != "Updated GmbH" {
		t.Errorf("expected updated name, got %q", c.CompanyName)
	}
}

func TestCustomerService_Update_NotFound(t *testing.T) {
	repo := &mockCustomerRepo{
		getByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.Customer, error) {
			return nil, domain.ErrCustomerNotFound
		},
	}
	svc := newTestCustomerService(repo)
	newName := "X"

	_, err := svc.Update(custCtx, uuid.New(), custTenantID, UpdateCustomerRequest{CompanyName: &newName})
	if err == nil {
		t.Fatal("expected error for not found")
	}
}

func TestCustomerService_List_DefaultPagination(t *testing.T) {
	called := false
	repo := &mockCustomerRepo{
		listFn: func(_ context.Context, _ uuid.UUID, f domain.CustomerFilter) ([]*domain.Customer, int64, error) {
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
	svc := newTestCustomerService(repo)
	_, _, _ = svc.List(custCtx, custTenantID, domain.CustomerFilter{})
	if !called {
		t.Fatal("expected list to be called")
	}
}

func TestCustomerService_Search_DefaultPagination(t *testing.T) {
	called := false
	repo := &mockCustomerRepo{
		searchFn: func(_ context.Context, _ uuid.UUID, _ string, page, perPage int) ([]*domain.Customer, int64, error) {
			called = true
			if page != 1 || perPage != 20 {
				t.Errorf("expected page=1,perPage=20 got %d,%d", page, perPage)
			}
			return nil, 0, nil
		},
	}
	svc := newTestCustomerService(repo)
	_, _, _ = svc.Search(custCtx, custTenantID, "test", 0, 0)
	if !called {
		t.Fatal("expected search to be called")
	}
}

func TestCustomerService_Delete_Success(t *testing.T) {
	svc := newTestCustomerService(&mockCustomerRepo{})
	err := svc.Delete(custCtx, uuid.New(), custTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestCustomerService_Delete_RepoError(t *testing.T) {
	repo := &mockCustomerRepo{
		deleteFn: func(_ context.Context, _, _ uuid.UUID) error {
			return errors.New("db error")
		},
	}
	svc := newTestCustomerService(repo)
	err := svc.Delete(custCtx, uuid.New(), custTenantID)
	if err == nil {
		t.Fatal("expected error from repo")
	}
}
