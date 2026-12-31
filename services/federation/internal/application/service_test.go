package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockPartnerRepo struct {
	createFn  func(ctx context.Context, p *domain.FederationPartner) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.FederationPartner, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.PartnerFilter) ([]*domain.FederationPartner, int64, error)
	updateFn  func(ctx context.Context, p *domain.FederationPartner) error
}

func (m *mockPartnerRepo) Create(ctx context.Context, p *domain.FederationPartner) error {
	if m.createFn != nil {
		return m.createFn(ctx, p)
	}
	return nil
}
func (m *mockPartnerRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.FederationPartner, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.FederationPartner{ID: id, TenantID: tenantID, PartnerName: "Test", Status: domain.PartnerStatusActive}, nil
}
func (m *mockPartnerRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.PartnerFilter) ([]*domain.FederationPartner, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockPartnerRepo) Update(ctx context.Context, p *domain.FederationPartner) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, p)
	}
	return nil
}

type mockFedRequestRepo struct {
	createFn  func(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.FederationRequest, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.RequestFilter) ([]*domain.FederationRequest, int64, error)
	updateFn  func(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error
}

func (m *mockFedRequestRepo) Create(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error {
	if m.createFn != nil {
		return m.createFn(ctx, r, e)
	}
	return nil
}
func (m *mockFedRequestRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.FederationRequest, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.FederationRequest{ID: id, TenantID: tenantID}, nil
}
func (m *mockFedRequestRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.RequestFilter) ([]*domain.FederationRequest, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
}
func (m *mockFedRequestRepo) Update(ctx context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, r, e)
	}
	return nil
}

var (
	fedTenantID = uuid.New()
	fedCtx      = context.Background()
)

func TestPartnerService_Create_Success(t *testing.T) {
	svc := NewPartnerService(&mockPartnerRepo{}, zerolog.Nop())
	p, err := svc.Create(fedCtx, fedTenantID, PartnerInput{PartnerName: "Eventrent GmbH"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if p.PartnerName != "Eventrent GmbH" {
		t.Errorf("expected name 'Eventrent GmbH', got %q", p.PartnerName)
	}
}

func TestPartnerService_Create_EmptyName(t *testing.T) {
	svc := NewPartnerService(&mockPartnerRepo{}, zerolog.Nop())
	_, err := svc.Create(fedCtx, fedTenantID, PartnerInput{})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

type stubProjects struct {
	name  string
	err   error
	calls int
}

func (s *stubProjects) ProjectName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	s.calls++
	return s.name, s.err
}

func validInput(partnerID uuid.UUID) SubRentalInput {
	return SubRentalInput{PartnerID: partnerID, ItemDescription: "Traverse 3 m", Quantity: 4, StartDate: "2027-03-01", EndDate: "2027-03-03"}
}

func TestPartnerInputValidation(t *testing.T) {
	svc := NewPartnerService(&mockPartnerRepo{}, zerolog.Nop())
	tests := map[string]struct {
		input PartnerInput
		want  error
	}{
		"blank name":     {PartnerInput{PartnerName: "  "}, domain.ErrMissingPartnerName},
		"bad email":      {PartnerInput{PartnerName: "A", Email: "Name <a@example.invalid>"}, domain.ErrInvalidPartnerEmail},
		"script url":     {PartnerInput{PartnerName: "A", PartnerURL: "javascript:alert(1)"}, domain.ErrInvalidPartnerURL},
		"unknown status": {PartnerInput{PartnerName: "A", Status: "pending"}, domain.ErrInvalidPartnerStatus},
		"valid":          {PartnerInput{PartnerName: "A", Email: "a@example.invalid", PartnerURL: "https://example.invalid"}, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := svc.Create(fedCtx, fedTenantID, tt.input); err != tt.want {
				t.Errorf("Create() = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestSubRentalCreateChecksPartnerAndProject(t *testing.T) {
	caller := Caller{TenantID: fedTenantID, Actor: domain.Actor{ID: uuid.New(), Name: "lager@example.invalid"}}
	project := uuid.New()
	tests := map[string]struct {
		partnerStatus string
		partnerErr    error
		projects      stubProjects
		want          error
	}{
		"ok":                  {partnerStatus: "active", projects: stubProjects{name: "Stadtfest"}},
		"blocked partner":     {partnerStatus: "blocked", want: domain.ErrPartnerNotActive},
		"foreign partner":     {partnerErr: domain.ErrPartnerNotFound, want: domain.ErrPartnerNotFound},
		"foreign project":     {partnerStatus: "active", projects: stubProjects{err: domain.ErrProjectNotFound}, want: domain.ErrProjectNotFound},
		"project unreachable": {partnerStatus: "active", projects: stubProjects{err: domain.ErrProjectUnavailable}, want: domain.ErrProjectUnavailable},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var saved *domain.FederationRequest
			partners := &mockPartnerRepo{getByIDFn: func(_ context.Context, id, _ uuid.UUID) (*domain.FederationPartner, error) {
				return &domain.FederationPartner{ID: id, PartnerName: "Lichtverleih", Status: tt.partnerStatus}, tt.partnerErr
			}}
			requests := &mockFedRequestRepo{
				createFn: func(_ context.Context, r *domain.FederationRequest, e *domain.RequestEvent) error {
					if e.ToStatus != "pending" || e.ActorID != caller.Actor.ID {
						t.Errorf("unexpected first event %+v", e)
					}
					saved = r
					return nil
				},
				getByIDFn: func(context.Context, uuid.UUID, uuid.UUID) (*domain.FederationRequest, error) { return saved, nil },
			}
			svc := NewRequestService(requests, partners, &tt.projects, zerolog.Nop())
			input := validInput(uuid.New())
			input.ProjectID = &project
			got, err := svc.Create(fedCtx, caller, input)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Create() error = %v, want %v", err, tt.want)
			}
			if tt.want != nil {
				if saved != nil {
					t.Fatal("rejected sub-rental was stored")
				}
				return
			}
			if got.Status != "pending" || got.ProjectName != "Stadtfest" || got.PartnerName != "Lichtverleih" || got.TotalCost != nil {
				t.Fatalf("unexpected sub-rental %+v", got)
			}
		})
	}
}

func TestSubRentalRejectsStaleAndClosedEdits(t *testing.T) {
	partner := uuid.New()
	status := domain.RequestStatusPending
	repo := &mockFedRequestRepo{getByIDFn: func(_ context.Context, id, tid uuid.UUID) (*domain.FederationRequest, error) {
		return &domain.FederationRequest{ID: id, TenantID: tid, PartnerID: &partner, Status: status, Revision: 3}, nil
	}}
	svc := NewRequestService(repo, &mockPartnerRepo{}, &stubProjects{}, zerolog.Nop())
	caller := Caller{TenantID: fedTenantID}
	if _, err := svc.Update(fedCtx, caller, uuid.New(), UpdateSubRentalInput{SubRentalInput: validInput(partner), ExpectedRevision: 2}); !errors.Is(err, domain.ErrRevisionConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	if _, err := svc.ChangeStatus(fedCtx, caller, uuid.New(), ChangeStatusInput{Status: "canceled", ExpectedRevision: 2}); !errors.Is(err, domain.ErrRevisionConflict) {
		t.Fatalf("stale status change: %v", err)
	}
	status = domain.RequestStatusReturned
	if _, err := svc.Update(fedCtx, caller, uuid.New(), UpdateSubRentalInput{SubRentalInput: validInput(partner), ExpectedRevision: 3}); !errors.Is(err, domain.ErrRequestClosed) {
		t.Fatalf("closed edit: %v", err)
	}
}
