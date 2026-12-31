package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockPolicyRepo struct {
	createFn  func(ctx context.Context, p *domain.InsurancePolicy) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InsurancePolicy, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.PolicyFilter) ([]*domain.InsurancePolicy, int64, error)
	updateFn  func(ctx context.Context, p *domain.InsurancePolicy) error
}

func (m *mockPolicyRepo) Create(ctx context.Context, p *domain.InsurancePolicy) error {
	if m.createFn != nil {
		return m.createFn(ctx, p)
	}
	return nil
}
func (m *mockPolicyRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InsurancePolicy, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.InsurancePolicy{ID: id, TenantID: tenantID, Name: "Test"}, nil
}
func (m *mockPolicyRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.PolicyFilter) ([]*domain.InsurancePolicy, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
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
	return nil, 0, nil
}

type mockClaimRepo struct {
	events    []*domain.ClaimEvent
	createFn  func(ctx context.Context, c *domain.InsuranceClaim) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InsuranceClaim, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID, f domain.ClaimFilter) ([]*domain.InsuranceClaim, int64, error)
	updateFn  func(ctx context.Context, c *domain.InsuranceClaim) error
}

func (m *mockClaimRepo) Create(ctx context.Context, c *domain.InsuranceClaim, event *domain.ClaimEvent) error {
	m.events = append(m.events, event)
	if m.createFn != nil {
		return m.createFn(ctx, c)
	}
	return nil
}
func (m *mockClaimRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.InsuranceClaim, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.InsuranceClaim{ID: id, TenantID: tenantID, Status: "reported"}, nil
}
func (m *mockClaimRepo) List(ctx context.Context, tenantID uuid.UUID, f domain.ClaimFilter) ([]*domain.InsuranceClaim, int64, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID, f)
	}
	return nil, 0, nil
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

var (
	insTenantID = uuid.New()
	insCtx      = context.Background()
)

// ---------------------------------------------------------------------------
// PolicyService tests
// ---------------------------------------------------------------------------

func TestPolicyService_Create_Success(t *testing.T) {
	svc := NewPolicyService(&mockPolicyRepo{}, zerolog.Nop())
	p, err := svc.Create(insCtx, insTenantID, CreatePolicyRequest{Name: "All-Risk"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if p.Name != "All-Risk" {
		t.Errorf("expected name 'All-Risk', got %q", p.Name)
	}
}

func TestPolicyService_Create_EmptyName(t *testing.T) {
	svc := NewPolicyService(&mockPolicyRepo{}, zerolog.Nop())
	_, err := svc.Create(insCtx, insTenantID, CreatePolicyRequest{})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestPolicyService_Create_RepoError(t *testing.T) {
	repo := &mockPolicyRepo{createFn: func(_ context.Context, _ *domain.InsurancePolicy) error { return errors.New("db") }}
	svc := NewPolicyService(repo, zerolog.Nop())
	_, err := svc.Create(insCtx, insTenantID, CreatePolicyRequest{Name: "Test"})
	if err == nil {
		t.Fatal("expected error from repo")
	}
}

// ---------------------------------------------------------------------------
// ClaimService tests
// ---------------------------------------------------------------------------

func TestClaimService_Create_Success(t *testing.T) {
	svc := newClaimService(&mockClaimRepo{})
	c, err := svc.Create(insCtx, insTenantID, Actor{UserID: uuid.New()}, CreateClaimRequest{
		PolicyID:    uuid.New().String(),
		Description: "Broken speaker",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if c.Status != "reported" {
		t.Errorf("expected status 'reported', got %q", c.Status)
	}
}

func TestClaimService_Create_MissingDescription(t *testing.T) {
	svc := newClaimService(&mockClaimRepo{})
	_, err := svc.Create(insCtx, insTenantID, Actor{UserID: uuid.New()}, CreateClaimRequest{PolicyID: uuid.New().String()})
	if err == nil {
		t.Fatal("expected error for missing description")
	}
}

func TestClaimService_Create_MissingPolicyID(t *testing.T) {
	svc := newClaimService(&mockClaimRepo{})
	_, err := svc.Create(insCtx, insTenantID, Actor{UserID: uuid.New()}, CreateClaimRequest{Description: "test"})
	if err == nil {
		t.Fatal("expected error for missing policy_id")
	}
}

func TestClaimService_UpdateStatus_InvalidTransition(t *testing.T) {
	svc := newClaimService(&mockClaimRepo{})
	// reported -> closed is not a valid direct transition
	_, err := svc.UpdateClaimStatus(insCtx, uuid.New(), insTenantID, Actor{UserID: uuid.New()}, UpdateClaimStatusRequest{Status: "closed"})
	if err == nil {
		t.Fatal("expected error for invalid transition")
	}
}

func TestClaimService_UpdateStatus_Success(t *testing.T) {
	svc := newClaimService(&mockClaimRepo{})
	// reported -> assessed is valid
	_, err := svc.UpdateClaimStatus(insCtx, uuid.New(), insTenantID, Actor{UserID: uuid.New()}, UpdateClaimStatusRequest{Status: "assessed"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func newClaimService(repo *mockClaimRepo) *ClaimService {
	return NewClaimService(repo, &mockPolicyRepo{}, stubReferences{}, zerolog.Nop())
}

func amount(value int64) *int64 { return &value }

func TestPolicyService_Create_RejectsInvalidData(t *testing.T) {
	svc := NewPolicyService(&mockPolicyRepo{}, zerolog.Nop())
	for name, req := range map[string]CreatePolicyRequest{
		"negative premium": {Name: "A", Premium: -1},
		"amount too large": {Name: "A", CoverageAmount: domain.MaxAmount + 1},
		"end before start": {Name: "A", StartDate: "2026-05-01", EndDate: "2026-04-30"},
		"broken date":      {Name: "A", StartDate: "2026-02-30"},
		"unknown type":     {Name: "A", CoverageType: "banana"},
		"blank name":       {Name: "   "},
	} {
		if _, err := svc.Create(insCtx, insTenantID, req); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestClaimService_Create_RecordsNamesAndFirstEvent(t *testing.T) {
	repo := &mockClaimRepo{}
	actor := Actor{UserID: uuid.New(), Email: "lager@example.invalid"}
	claim, err := newClaimService(repo).Create(insCtx, insTenantID, actor, CreateClaimRequest{
		PolicyID: uuid.NewString(), EquipmentID: uuid.NewString(), ProjectID: uuid.NewString(),
		Description: "Kabelbrand", DamageType: "fire", IncidentDate: "2026-01-15",
	})
	if err != nil {
		t.Fatal(err)
	}
	if claim.EquipmentName != "LED-Scheinwerfer" || claim.ProjectName != "Stadtfest" {
		t.Fatalf("names not taken from the owning services: %+v", claim)
	}
	if len(repo.events) != 1 || repo.events[0].ToStatus != domain.StatusReported || repo.events[0].ChangedByEmail != actor.Email {
		t.Fatalf("missing first history entry: %+v", repo.events)
	}
}

func TestClaimService_Create_RejectsForeignReferences(t *testing.T) {
	policies := &mockPolicyRepo{getByIDFn: func(context.Context, uuid.UUID, uuid.UUID) (*domain.InsurancePolicy, error) {
		return nil, domain.ErrPolicyNotFound
	}}
	req := CreateClaimRequest{PolicyID: uuid.NewString(), Description: "x"}
	svc := NewClaimService(&mockClaimRepo{}, policies, stubReferences{}, zerolog.Nop())
	if _, err := svc.Create(insCtx, insTenantID, Actor{}, req); !errors.Is(err, domain.ErrPolicyNotFound) {
		t.Fatalf("foreign policy accepted: %v", err)
	}
	req.EquipmentID = uuid.NewString()
	svc = NewClaimService(&mockClaimRepo{}, &mockPolicyRepo{}, stubReferences{err: domain.ErrEquipmentNotFound}, zerolog.Nop())
	if _, err := svc.Create(insCtx, insTenantID, Actor{}, req); !errors.Is(err, domain.ErrEquipmentNotFound) {
		t.Fatalf("foreign device accepted: %v", err)
	}
}

func TestClaimService_Update_CannotBypassWorkflow(t *testing.T) {
	status := domain.StatusClosed
	_, err := newClaimService(&mockClaimRepo{}).Update(insCtx, uuid.New(), insTenantID, Actor{}, UpdateClaimRequest{Status: &status})
	if !errors.Is(err, domain.ErrStatusViaTransition) {
		t.Fatalf("status changed without workflow: %v", err)
	}
}

func TestClaimService_Update_FinishedClaimAcceptsOnlyNotes(t *testing.T) {
	repo := &mockClaimRepo{getByIDFn: func(_ context.Context, id, tenant uuid.UUID) (*domain.InsuranceClaim, error) {
		return &domain.InsuranceClaim{ID: id, TenantID: tenant, Status: domain.StatusClosed, Description: "x", DamageType: "other"}, nil
	}}
	svc, note := newClaimService(repo), "Belege archiviert"
	if _, err := svc.Update(insCtx, uuid.New(), insTenantID, Actor{}, UpdateClaimRequest{DamageAmount: amount(1)}); !errors.Is(err, domain.ErrClaimFinished) {
		t.Fatalf("closed claim changed: %v", err)
	}
	claim, err := svc.Update(insCtx, uuid.New(), insTenantID, Actor{}, UpdateClaimRequest{InsurerNotes: &note})
	if err != nil || claim.InsurerNotes != note {
		t.Fatalf("note not accepted: %+v %v", claim, err)
	}
}
