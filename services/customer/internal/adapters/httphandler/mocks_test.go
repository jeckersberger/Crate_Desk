package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// --- Mock Customer Repository ---

type mockCustomerRepo struct {
	customers map[uuid.UUID]*domain.Customer
}

func newMockCustomerRepo() *mockCustomerRepo {
	return &mockCustomerRepo{customers: make(map[uuid.UUID]*domain.Customer)}
}

func (m *mockCustomerRepo) Create(_ context.Context, c *domain.Customer) error {
	m.customers[c.ID] = c
	return nil
}

func (m *mockCustomerRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Customer, error) {
	if c, ok := m.customers[id]; ok && c.TenantID == tenantID {
		return c, nil
	}
	return nil, domain.ErrCustomerNotFound
}

func (m *mockCustomerRepo) List(_ context.Context, tenantID uuid.UUID, filter domain.CustomerFilter) ([]*domain.Customer, int64, error) {
	var result []*domain.Customer
	for _, c := range m.customers {
		if c.TenantID == tenantID {
			result = append(result, c)
		}
	}
	total := int64(len(result))
	page := filter.Page
	perPage := filter.PerPage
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

func (m *mockCustomerRepo) Update(_ context.Context, c *domain.Customer) error {
	if _, ok := m.customers[c.ID]; !ok {
		return domain.ErrCustomerNotFound
	}
	m.customers[c.ID] = c
	return nil
}

func (m *mockCustomerRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	if c, ok := m.customers[id]; ok && c.TenantID == tenantID {
		delete(m.customers, id)
		return nil
	}
	return domain.ErrCustomerNotFound
}

func (m *mockCustomerRepo) Search(_ context.Context, tenantID uuid.UUID, _ string, page, perPage int) ([]*domain.Customer, int64, error) {
	var result []*domain.Customer
	for _, c := range m.customers {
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

// --- Mock Contact Repository ---

type mockContactRepo struct {
	contacts map[uuid.UUID]*domain.Contact
}

func newMockContactRepo() *mockContactRepo {
	return &mockContactRepo{contacts: make(map[uuid.UUID]*domain.Contact)}
}

func (m *mockContactRepo) Create(_ context.Context, c *domain.Contact) error {
	m.contacts[c.ID] = c
	return nil
}

func (m *mockContactRepo) GetByID(_ context.Context, id, tenantID uuid.UUID) (*domain.Contact, error) {
	if c, ok := m.contacts[id]; ok && c.TenantID == tenantID {
		return c, nil
	}
	return nil, domain.ErrContactNotFound
}

func (m *mockContactRepo) ListByCustomer(_ context.Context, customerID, tenantID uuid.UUID) ([]*domain.Contact, error) {
	var result []*domain.Contact
	for _, c := range m.contacts {
		if c.CustomerID == customerID && c.TenantID == tenantID {
			result = append(result, c)
		}
	}
	return result, nil
}

func (m *mockContactRepo) Update(_ context.Context, c *domain.Contact) error {
	if _, ok := m.contacts[c.ID]; !ok {
		return domain.ErrContactNotFound
	}
	m.contacts[c.ID] = c
	return nil
}

func (m *mockContactRepo) Delete(_ context.Context, id, tenantID uuid.UUID) error {
	if c, ok := m.contacts[id]; ok && c.TenantID == tenantID {
		delete(m.contacts, id)
		return nil
	}
	return domain.ErrContactNotFound
}

// --- Mock Contact Note Repository ---

type mockContactNoteRepo struct {
	notes map[uuid.UUID]*domain.ContactNote
}

func newMockContactNoteRepo() *mockContactNoteRepo {
	return &mockContactNoteRepo{notes: make(map[uuid.UUID]*domain.ContactNote)}
}

func (m *mockContactNoteRepo) Create(_ context.Context, n *domain.ContactNote) error {
	m.notes[n.ID] = n
	return nil
}

func (m *mockContactNoteRepo) ListByContact(_ context.Context, contactID, tenantID uuid.UUID) ([]*domain.ContactNote, error) {
	var result []*domain.ContactNote
	for _, n := range m.notes {
		if n.ContactID == contactID && n.TenantID == tenantID {
			result = append(result, n)
		}
	}
	return result, nil
}
