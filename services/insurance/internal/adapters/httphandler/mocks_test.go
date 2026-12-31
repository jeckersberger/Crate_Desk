package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

type mockPolicyRepo struct {
	createFn  func(ctx context.Context, p *domain.InsurancePolicy) error
	getByIDFn func(ctx context.Context, id, tid uuid.UUID) (*domain.InsurancePolicy, error)
	listFn    func(ctx context.Context, tid uuid.UUID, f domain.PolicyFilter) ([]*domain.InsurancePolicy, int64, error)
	updateFn  func(ctx context.Context, p *domain.InsurancePolicy) error
}

func (m *mockPolicyRepo) Create(ctx context.Context, p *domain.InsurancePolicy) error {
	if m.createFn != nil {
		return m.createFn(ctx, p)
	}
	return nil
}
func (m *mockPolicyRepo) GetByID(ctx context.Context, id, tid uuid.UUID) (*domain.InsurancePolicy, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tid)
	}
	return &domain.InsurancePolicy{ID: id, TenantID: tid, Name: "All Risk"}, nil
}
func (m *mockPolicyRepo) List(ctx context.Context, tid uuid.UUID, f domain.PolicyFilter) ([]*domain.InsurancePolicy, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tid, f)
	}
	return []*domain.InsurancePolicy{}, 0, nil
}
func (m *mockPolicyRepo) Update(ctx context.Context, p *domain.InsurancePolicy) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, p)
	}
	return nil
}

type mockInsuredEquipRepo struct {
	removed        []uuid.UUID
	addFn          func(ctx context.Context, eq *domain.InsuredEquipment) error
	listByPolicyFn func(ctx context.Context, policyID, tenantID uuid.UUID, f domain.EquipmentFilter) ([]*domain.InsuredEquipment, int64, error)
}

func (m *mockInsuredEquipRepo) Add(ctx context.Context, eq *domain.InsuredEquipment) error {
	if m.addFn != nil {
		return m.addFn(ctx, eq)
	}
	return nil
}
func (m *mockInsuredEquipRepo) ListByPolicy(ctx context.Context, policyID, tenantID uuid.UUID, f domain.EquipmentFilter) ([]*domain.InsuredEquipment, int64, error) {
	if m.listByPolicyFn != nil {
		return m.listByPolicyFn(ctx, policyID, tenantID, f)
	}
	return []*domain.InsuredEquipment{}, 0, nil
}

type mockClaimRepo struct {
	events    []*domain.ClaimEvent
	createFn  func(ctx context.Context, c *domain.InsuranceClaim) error
	getByIDFn func(ctx context.Context, id, tid uuid.UUID) (*domain.InsuranceClaim, error)
	listFn    func(ctx context.Context, tid uuid.UUID, f domain.ClaimFilter) ([]*domain.InsuranceClaim, int64, error)
	updateFn  func(ctx context.Context, c *domain.InsuranceClaim) error
}

func (m *mockClaimRepo) Create(ctx context.Context, c *domain.InsuranceClaim, event *domain.ClaimEvent) error {
	m.events = append(m.events, event)
	if m.createFn != nil {
		return m.createFn(ctx, c)
	}
	return nil
}
func (m *mockClaimRepo) GetByID(ctx context.Context, id, tid uuid.UUID) (*domain.InsuranceClaim, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tid)
	}
	return &domain.InsuranceClaim{ID: id, TenantID: tid, Status: "reported"}, nil
}
func (m *mockClaimRepo) List(ctx context.Context, tid uuid.UUID, f domain.ClaimFilter) ([]*domain.InsuranceClaim, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tid, f)
	}
	return []*domain.InsuranceClaim{}, 0, nil
}
func (m *mockClaimRepo) Update(ctx context.Context, c *domain.InsuranceClaim) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, c)
	}
	return nil
}

func (m *mockPolicyRepo) Summary(context.Context, uuid.UUID, string) (*domain.Summary, error) {
	return &domain.Summary{PoliciesTotal: 1, AnnualPremium: 120000}, nil
}

func (m *mockInsuredEquipRepo) Remove(_ context.Context, id, _, _ uuid.UUID) error {
	m.removed = append(m.removed, id)
	return nil
}

func (m *mockClaimRepo) ChangeStatus(_ context.Context, _ *domain.InsuranceClaim, event *domain.ClaimEvent) error {
	m.events = append(m.events, event)
	return nil
}

func (m *mockClaimRepo) History(context.Context, uuid.UUID, uuid.UUID) ([]*domain.ClaimEvent, error) {
	return m.events, nil
}

type stubReferences struct{ err error }

func (s stubReferences) Equipment(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "LED-Scheinwerfer", s.err
}

func (s stubReferences) Project(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Stadtfest", s.err
}
