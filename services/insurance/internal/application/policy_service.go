package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

type CreatePolicyRequest struct {
	Name           string `json:"name"`
	Provider       string `json:"provider"`
	PolicyNumber   string `json:"policy_number"`
	CoverageType   string `json:"coverage_type"`
	CoverageAmount int64  `json:"coverage_amount"`
	Deductible     int64  `json:"deductible"`
	Premium        int64  `json:"premium"`
	StartDate      string `json:"start_date"`
	EndDate        string `json:"end_date"`
	IsActive       *bool  `json:"is_active"`
	Notes          string `json:"notes"`
}

type UpdatePolicyRequest struct {
	Name           *string `json:"name"`
	Provider       *string `json:"provider"`
	PolicyNumber   *string `json:"policy_number"`
	CoverageType   *string `json:"coverage_type"`
	CoverageAmount *int64  `json:"coverage_amount"`
	Deductible     *int64  `json:"deductible"`
	Premium        *int64  `json:"premium"`
	StartDate      *string `json:"start_date"`
	EndDate        *string `json:"end_date"`
	IsActive       *bool   `json:"is_active"`
	Notes          *string `json:"notes"`
}

type PolicyService struct {
	repo   domain.InsurancePolicyRepository
	logger zerolog.Logger
}

func NewPolicyService(repo domain.InsurancePolicyRepository, logger zerolog.Logger) *PolicyService {
	return &PolicyService{
		repo:   repo,
		logger: logger.With().Str("service", "policy").Logger(),
	}
}

func (s *PolicyService) Create(ctx context.Context, tenantID uuid.UUID, req CreatePolicyRequest) (*domain.InsurancePolicy, error) {
	policy := &domain.InsurancePolicy{
		ID:             uuid.New(),
		TenantID:       tenantID,
		Name:           req.Name,
		Provider:       req.Provider,
		PolicyNumber:   req.PolicyNumber,
		CoverageType:   req.CoverageType,
		CoverageAmount: req.CoverageAmount,
		Deductible:     req.Deductible,
		Premium:        req.Premium,
		StartDate:      &req.StartDate,
		EndDate:        &req.EndDate,
		IsActive:       req.IsActive == nil || *req.IsActive,
		Notes:          req.Notes,
	}
	if policy.CoverageType == "" {
		policy.CoverageType = "all_risk"
	}
	if err := validateCoverageType(policy.CoverageType); err != nil {
		return nil, err
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, policy); err != nil {
		return nil, err
	}

	s.logger.Info().Str("policy_id", policy.ID.String()).Msg("insurance policy created")
	return policy, nil
}

func (s *PolicyService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.InsurancePolicy, error) {
	return s.repo.GetByID(ctx, id, tenantID)
}

func (s *PolicyService) List(ctx context.Context, tenantID uuid.UUID, filter domain.PolicyFilter) ([]*domain.InsurancePolicy, int64, error) {
	return s.repo.List(ctx, tenantID, filter)
}

func (s *PolicyService) Summary(ctx context.Context, tenantID uuid.UUID) (*domain.Summary, error) {
	return s.repo.Summary(ctx, tenantID, today())
}

func (s *PolicyService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdatePolicyRequest) (*domain.InsurancePolicy, error) {
	existing, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}

	// An unchanged type from older data stays valid.
	if req.CoverageType != nil && *req.CoverageType != existing.CoverageType {
		if err := validateCoverageType(*req.CoverageType); err != nil {
			return nil, err
		}
	}
	set(&existing.Name, req.Name)
	set(&existing.Provider, req.Provider)
	set(&existing.PolicyNumber, req.PolicyNumber)
	set(&existing.CoverageType, req.CoverageType)
	set(&existing.CoverageAmount, req.CoverageAmount)
	set(&existing.Deductible, req.Deductible)
	set(&existing.Premium, req.Premium)
	set(&existing.IsActive, req.IsActive)
	set(&existing.Notes, req.Notes)
	if req.StartDate != nil {
		existing.StartDate = req.StartDate
	}
	if req.EndDate != nil {
		existing.EndDate = req.EndDate
	}

	if err := existing.Validate(); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	return existing, nil
}

func validateCoverageType(value string) error {
	if !domain.CoverageTypes[value] {
		return domain.Invalid("Unbekannte Versicherungsart")
	}
	return nil
}
