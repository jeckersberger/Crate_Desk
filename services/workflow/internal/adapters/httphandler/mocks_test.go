package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

type mockDefRepo struct {
	created   *domain.WorkflowDefinition
	getByIDFn func(id, tid uuid.UUID) (*domain.WorkflowDefinition, error)
}

func (m *mockDefRepo) Create(_ context.Context, d *domain.WorkflowDefinition) error {
	m.created = d
	return nil
}
func (m *mockDefRepo) GetByID(_ context.Context, id, tid uuid.UUID) (*domain.WorkflowDefinition, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(id, tid)
	}
	return &domain.WorkflowDefinition{ID: id, TenantID: tid, Name: "Rücknahme", IsActive: true, Steps: []domain.WorkflowStep{{Name: "Zählen"}}}, nil
}
func (m *mockDefRepo) List(_ context.Context, tid uuid.UUID, _ domain.DefinitionFilter) ([]*domain.WorkflowDefinition, int64, error) {
	return []*domain.WorkflowDefinition{{ID: uuid.New(), TenantID: tid, Name: "Rücknahme"}}, 1, nil
}
func (m *mockDefRepo) Update(context.Context, *domain.WorkflowDefinition) error { return nil }

type mockInstRepo struct {
	filter    domain.InstanceFilter
	updated   *domain.WorkflowInstance
	getByIDFn func(id, tid uuid.UUID) (*domain.WorkflowInstance, error)
}

func (m *mockInstRepo) Create(context.Context, *domain.WorkflowInstance, *domain.WorkflowAction) error {
	return nil
}
func (m *mockInstRepo) GetByID(_ context.Context, id, tid uuid.UUID) (*domain.WorkflowInstance, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(id, tid)
	}
	return &domain.WorkflowInstance{ID: id, TenantID: tid, Status: domain.StatusActive, Revision: 1, Steps: []domain.WorkflowStep{{Name: "Zählen"}}}, nil
}
func (m *mockInstRepo) List(_ context.Context, _ uuid.UUID, f domain.InstanceFilter) ([]*domain.WorkflowInstance, int64, error) {
	m.filter = f
	return []*domain.WorkflowInstance{}, 0, nil
}
func (m *mockInstRepo) Update(_ context.Context, i *domain.WorkflowInstance, _ *domain.WorkflowAction) error {
	m.updated = i
	return nil
}
func (m *mockInstRepo) AddAction(context.Context, uuid.UUID, uuid.UUID, *domain.WorkflowAction) error {
	return nil
}

type mockServices struct{}

func (mockServices) ProjectName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Stadtfest", nil
}
func (mockServices) UserName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Alex Beispiel", nil
}
func (mockServices) Notify(context.Context, string, domain.Notification) error { return nil }
