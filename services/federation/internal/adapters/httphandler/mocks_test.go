package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

type mockPartnerRepo struct {
	createFn  func(ctx context.Context, p *domain.FederationPartner) error
	getByIDFn func(ctx context.Context, id, tid uuid.UUID) (*domain.FederationPartner, error)
	listFn    func(ctx context.Context, tid uuid.UUID, f domain.PartnerFilter) ([]*domain.FederationPartner, int64, error)
	updateFn  func(ctx context.Context, p *domain.FederationPartner) error
}

func (m *mockPartnerRepo) Create(ctx context.Context, p *domain.FederationPartner) error {
	if m.createFn != nil {
		return m.createFn(ctx, p)
	}
	return nil
}
func (m *mockPartnerRepo) GetByID(ctx context.Context, id, tid uuid.UUID) (*domain.FederationPartner, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tid)
	}
	return &domain.FederationPartner{ID: id, TenantID: tid, PartnerName: "Acme Rentals", Status: domain.PartnerStatusActive}, nil
}
func (m *mockPartnerRepo) List(ctx context.Context, tid uuid.UUID, f domain.PartnerFilter) ([]*domain.FederationPartner, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tid, f)
	}
	return []*domain.FederationPartner{}, 0, nil
}
func (m *mockPartnerRepo) Update(ctx context.Context, p *domain.FederationPartner) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, p)
	}
	return nil
}

type mockRequestRepo struct {
	createFn  func(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error
	getByIDFn func(ctx context.Context, id, tid uuid.UUID) (*domain.FederationRequest, error)
	listFn    func(ctx context.Context, tid uuid.UUID, f domain.RequestFilter) ([]*domain.FederationRequest, int64, error)
	updateFn  func(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error
}

func (m *mockRequestRepo) Create(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error {
	if m.createFn != nil {
		return m.createFn(ctx, r, e)
	}
	return nil
}
func (m *mockRequestRepo) GetByID(ctx context.Context, id, tid uuid.UUID) (*domain.FederationRequest, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tid)
	}
	return &domain.FederationRequest{ID: id, TenantID: tid, Status: "pending", Revision: 1}, nil
}
func (m *mockRequestRepo) List(ctx context.Context, tid uuid.UUID, f domain.RequestFilter) ([]*domain.FederationRequest, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tid, f)
	}
	return []*domain.FederationRequest{}, 0, nil
}
func (m *mockRequestRepo) Update(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, r, e)
	}
	return nil
}
