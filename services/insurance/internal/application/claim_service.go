package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

type CreateClaimRequest struct {
	PolicyID     string `json:"policy_id"`
	EquipmentID  string `json:"equipment_id"`
	ProjectID    string `json:"project_id"`
	ClaimNumber  string `json:"claim_number"`
	Description  string `json:"description"`
	DamageType   string `json:"damage_type"`
	DamageAmount int64  `json:"damage_amount"`
	ClaimAmount  int64  `json:"claim_amount"`
	IncidentDate string `json:"incident_date"`
	Notes        string `json:"notes"`
}

// UpdateClaimRequest changes the case data. An empty equipment_id or project_id removes the reference.
type UpdateClaimRequest struct {
	EquipmentID  *string `json:"equipment_id"`
	ProjectID    *string `json:"project_id"`
	ClaimNumber  *string `json:"claim_number"`
	Description  *string `json:"description"`
	DamageType   *string `json:"damage_type"`
	DamageAmount *int64  `json:"damage_amount"`
	ClaimAmount  *int64  `json:"claim_amount"`
	Status       *string `json:"status"`
	IncidentDate *string `json:"incident_date"`
	Notes        *string `json:"notes"`
	InsurerNotes *string `json:"insurer_notes"`
}

func (r UpdateClaimRequest) onlyNotes() bool {
	return r.EquipmentID == nil && r.ProjectID == nil && r.ClaimNumber == nil && r.Description == nil &&
		r.DamageType == nil && r.DamageAmount == nil && r.ClaimAmount == nil && r.IncidentDate == nil
}

// UpdateClaimStatusRequest holds the data for a claim status transition.
// Amount is the claimed (claim_submitted), approved (claim_approved) or paid (closed) amount in cents.
type UpdateClaimStatusRequest struct {
	Status string `json:"status"`
	Amount *int64 `json:"amount"`
	Notes  string `json:"notes"`
}

// Actor identifies the signed-in user of a request.
type Actor struct {
	UserID        uuid.UUID
	Email         string
	Authorization string
}

type ClaimService struct {
	repo       domain.InsuranceClaimRepository
	policyRepo domain.InsurancePolicyRepository
	references domain.ReferenceChecker
	logger     zerolog.Logger
}

func NewClaimService(repo domain.InsuranceClaimRepository, policyRepo domain.InsurancePolicyRepository, references domain.ReferenceChecker, logger zerolog.Logger) *ClaimService {
	return &ClaimService{
		repo:       repo,
		policyRepo: policyRepo,
		references: references,
		logger:     logger.With().Str("service", "claim").Logger(),
	}
}

func (s *ClaimService) Create(ctx context.Context, tenantID uuid.UUID, actor Actor, req CreateClaimRequest) (*domain.InsuranceClaim, error) {
	if req.PolicyID == "" {
		return nil, domain.Invalid("Police ist erforderlich")
	}
	policyID, err := parseReference(req.PolicyID, "Police")
	if err != nil {
		return nil, err
	}

	claim := &domain.InsuranceClaim{
		ID:           uuid.New(),
		PolicyID:     policyID,
		TenantID:     tenantID,
		ClaimNumber:  req.ClaimNumber,
		Description:  req.Description,
		DamageType:   req.DamageType,
		DamageAmount: req.DamageAmount,
		ClaimAmount:  req.ClaimAmount,
		Status:       domain.StatusReported,
		IncidentDate: &req.IncidentDate,
		Notes:        req.Notes,
		CreatedBy:    &actor.UserID,
	}
	if claim.DamageType == "" {
		claim.DamageType = "other"
	}
	if err := claim.Validate(today()); err != nil {
		return nil, err
	}
	if _, err := s.policyRepo.GetByID(ctx, policyID, tenantID); err != nil {
		return nil, err
	}
	if err := s.assignEquipment(ctx, claim, actor, req.EquipmentID); err != nil {
		return nil, err
	}
	if err := s.assignProject(ctx, claim, actor, req.ProjectID); err != nil {
		return nil, err
	}

	event := &domain.ClaimEvent{ID: uuid.New(), ClaimID: claim.ID, TenantID: tenantID, ToStatus: claim.Status, ChangedBy: &actor.UserID, ChangedByEmail: actor.Email}
	if err := s.repo.Create(ctx, claim, event); err != nil {
		return nil, err
	}

	s.logger.Info().Str("claim_id", claim.ID.String()).Msg("insurance claim created")
	return claim, nil
}

func (s *ClaimService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.InsuranceClaim, error) {
	return s.repo.GetByID(ctx, id, tenantID)
}

func (s *ClaimService) List(ctx context.Context, tenantID uuid.UUID, filter domain.ClaimFilter) ([]*domain.InsuranceClaim, int64, error) {
	return s.repo.List(ctx, tenantID, filter)
}

func (s *ClaimService) History(ctx context.Context, id, tenantID uuid.UUID) ([]*domain.ClaimEvent, error) {
	if _, err := s.repo.GetByID(ctx, id, tenantID); err != nil {
		return nil, err
	}
	return s.repo.History(ctx, id, tenantID)
}

// Update changes the case data. The status only changes through UpdateClaimStatus.
func (s *ClaimService) Update(ctx context.Context, id, tenantID uuid.UUID, actor Actor, req UpdateClaimRequest) (*domain.InsuranceClaim, error) {
	existing, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if req.Status != nil && *req.Status != existing.Status {
		return nil, domain.ErrStatusViaTransition
	}
	if existing.Finished() && !req.onlyNotes() {
		return nil, domain.ErrClaimFinished
	}

	set(&existing.ClaimNumber, req.ClaimNumber)
	set(&existing.Description, req.Description)
	set(&existing.DamageType, req.DamageType)
	set(&existing.DamageAmount, req.DamageAmount)
	set(&existing.ClaimAmount, req.ClaimAmount)
	set(&existing.Notes, req.Notes)
	set(&existing.InsurerNotes, req.InsurerNotes)
	if req.IncidentDate != nil {
		existing.IncidentDate = req.IncidentDate
	}
	if err := existing.Validate(today()); err != nil {
		return nil, err
	}
	if req.EquipmentID != nil {
		if err := s.assignEquipment(ctx, existing, actor, *req.EquipmentID); err != nil {
			return nil, err
		}
	}
	if req.ProjectID != nil {
		if err := s.assignProject(ctx, existing, actor, *req.ProjectID); err != nil {
			return nil, err
		}
	}

	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	return existing, nil
}

// UpdateClaimStatus validates and applies a status transition on a claim.
func (s *ClaimService) UpdateClaimStatus(ctx context.Context, id, tenantID uuid.UUID, actor Actor, req UpdateClaimStatusRequest) (*domain.InsuranceClaim, error) {
	existing, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	event, err := existing.Apply(domain.Transition{To: req.Status, Amount: req.Amount, Notes: req.Notes}, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	event.ChangedBy, event.ChangedByEmail = &actor.UserID, actor.Email
	if err := s.repo.ChangeStatus(ctx, existing, event); err != nil {
		return nil, err
	}

	s.logger.Info().Str("claim_id", id.String()).Str("from_status", event.FromStatus).Str("new_status", event.ToStatus).
		Msg("insurance claim status updated")
	return existing, nil
}

func (s *ClaimService) assignEquipment(ctx context.Context, claim *domain.InsuranceClaim, actor Actor, value string) error {
	id, name, err := resolve(claim.EquipmentID, claim.EquipmentName, "Gerät", value, func(id uuid.UUID) (string, error) {
		return s.references.Equipment(ctx, actor.Authorization, claim.TenantID, id)
	})
	if err != nil {
		return err
	}
	claim.EquipmentID, claim.EquipmentName = id, name
	return nil
}

func (s *ClaimService) assignProject(ctx context.Context, claim *domain.InsuranceClaim, actor Actor, value string) error {
	id, name, err := resolve(claim.ProjectID, claim.ProjectName, "Projekt", value, func(id uuid.UUID) (string, error) {
		return s.references.Project(ctx, actor.Authorization, claim.TenantID, id)
	})
	if err != nil {
		return err
	}
	claim.ProjectID, claim.ProjectName = id, name
	return nil
}

// resolve keeps an unchanged reference, so a case stays editable after the device or project was deleted.
func resolve(current *uuid.UUID, currentName, label, value string, check func(uuid.UUID) (string, error)) (*uuid.UUID, string, error) {
	if value == "" {
		return nil, "", nil
	}
	id, err := parseReference(value, label)
	if err != nil {
		return nil, "", err
	}
	if current != nil && *current == id {
		return current, currentName, nil
	}
	name, err := check(id)
	if err != nil {
		return nil, "", err
	}
	return &id, name, nil
}
