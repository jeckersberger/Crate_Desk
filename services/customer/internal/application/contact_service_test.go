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

type mockContactRepo struct {
	createFn         func(ctx context.Context, c *domain.Contact) error
	getByIDFn        func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Contact, error)
	listByCustomerFn func(ctx context.Context, customerID uuid.UUID, tenantID uuid.UUID) ([]*domain.Contact, error)
	updateFn         func(ctx context.Context, c *domain.Contact) error
	deleteFn         func(ctx context.Context, id, tenantID uuid.UUID) error
}

func (m *mockContactRepo) Create(ctx context.Context, c *domain.Contact) error {
	if m.createFn != nil {
		return m.createFn(ctx, c)
	}
	return nil
}
func (m *mockContactRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Contact, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Contact{ID: id, TenantID: tenantID, FirstName: "Max", LastName: "Muster"}, nil
}
func (m *mockContactRepo) ListByCustomer(ctx context.Context, customerID uuid.UUID, tenantID uuid.UUID) ([]*domain.Contact, error) {
	if m.listByCustomerFn != nil {
		return m.listByCustomerFn(ctx, customerID, tenantID)
	}
	return nil, nil
}
func (m *mockContactRepo) Update(ctx context.Context, c *domain.Contact) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, c)
	}
	return nil
}
func (m *mockContactRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

type mockNoteRepo struct {
	createFn        func(ctx context.Context, n *domain.ContactNote) error
	listByContactFn func(ctx context.Context, contactID uuid.UUID, tenantID uuid.UUID) ([]*domain.ContactNote, error)
}

func (m *mockNoteRepo) Create(ctx context.Context, n *domain.ContactNote) error {
	if m.createFn != nil {
		return m.createFn(ctx, n)
	}
	return nil
}
func (m *mockNoteRepo) ListByContact(ctx context.Context, contactID uuid.UUID, tenantID uuid.UUID) ([]*domain.ContactNote, error) {
	if m.listByContactFn != nil {
		return m.listByContactFn(ctx, contactID, tenantID)
	}
	return nil, nil
}

func newTestContactService(cr *mockContactRepo, nr *mockNoteRepo) *ContactService {
	return NewContactService(cr, nr, zerolog.Nop())
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestContactService_Create_Success(t *testing.T) {
	svc := newTestContactService(&mockContactRepo{}, &mockNoteRepo{})

	c, err := svc.Create(custCtx, custTenantID, CreateContactRequest{
		CustomerID: uuid.New(),
		FirstName:  "Max",
		LastName:   "Muster",
		Email:      "max@example.com",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if c.FirstName != "Max" {
		t.Errorf("expected first_name 'Max', got %q", c.FirstName)
	}
}

func TestContactService_Create_MissingNames(t *testing.T) {
	svc := newTestContactService(&mockContactRepo{}, &mockNoteRepo{})

	_, err := svc.Create(custCtx, custTenantID, CreateContactRequest{
		CustomerID: uuid.New(),
		FirstName:  "",
		LastName:   "Muster",
	})
	if err == nil {
		t.Fatal("expected error for missing first_name")
	}

	_, err = svc.Create(custCtx, custTenantID, CreateContactRequest{
		CustomerID: uuid.New(),
		FirstName:  "Max",
		LastName:   "",
	})
	if err == nil {
		t.Fatal("expected error for missing last_name")
	}
}

func TestContactService_Update_Success(t *testing.T) {
	svc := newTestContactService(&mockContactRepo{}, &mockNoteRepo{})
	newFirst := "Updated"

	c, err := svc.Update(custCtx, uuid.New(), custTenantID, UpdateContactRequest{FirstName: &newFirst})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if c.FirstName != "Updated" {
		t.Errorf("expected updated first_name, got %q", c.FirstName)
	}
}

func TestContactService_Update_NotFound(t *testing.T) {
	repo := &mockContactRepo{
		getByIDFn: func(_ context.Context, _, _ uuid.UUID) (*domain.Contact, error) {
			return nil, domain.ErrContactNotFound
		},
	}
	svc := newTestContactService(repo, &mockNoteRepo{})
	n := "X"

	_, err := svc.Update(custCtx, uuid.New(), custTenantID, UpdateContactRequest{FirstName: &n})
	if err == nil {
		t.Fatal("expected error for not found")
	}
}

func TestContactService_AddNote_Success(t *testing.T) {
	svc := newTestContactService(&mockContactRepo{}, &mockNoteRepo{})
	userID := uuid.New()

	note, err := svc.AddNote(custCtx, custTenantID, uuid.New(), &userID, CreateContactNoteRequest{Content: "Important note"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if note.Content != "Important note" {
		t.Errorf("expected note content 'Important note', got %q", note.Content)
	}
}

func TestContactService_AddNote_EmptyContent(t *testing.T) {
	svc := newTestContactService(&mockContactRepo{}, &mockNoteRepo{})
	userID := uuid.New()

	_, err := svc.AddNote(custCtx, custTenantID, uuid.New(), &userID, CreateContactNoteRequest{Content: ""})
	if err == nil {
		t.Fatal("expected error for empty content")
	}
}

func TestContactService_AddNote_RepoError(t *testing.T) {
	nr := &mockNoteRepo{
		createFn: func(_ context.Context, _ *domain.ContactNote) error {
			return errors.New("db error")
		},
	}
	svc := newTestContactService(&mockContactRepo{}, nr)
	userID := uuid.New()

	_, err := svc.AddNote(custCtx, custTenantID, uuid.New(), &userID, CreateContactNoteRequest{Content: "test"})
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

func TestContactService_Delete_Success(t *testing.T) {
	svc := newTestContactService(&mockContactRepo{}, &mockNoteRepo{})
	err := svc.Delete(custCtx, uuid.New(), custTenantID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}
