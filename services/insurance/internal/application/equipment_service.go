package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

type AddEquipmentRequest struct {
	EquipmentID  string `json:"equipment_id"`
	InsuredValue int64  `json:"insured_value"`
}

type EquipmentService struct {
	repo       domain.InsuredEquipmentRepository
	policyRepo domain.InsurancePolicyRepository
	references domain.ReferenceChecker
	logger     zerolog.Logger
}

func NewEquipmentService(repo domain.InsuredEquipmentRepository, policyRepo domain.InsurancePolicyRepository, references domain.ReferenceChecker, logger zerolog.Logger) *EquipmentService {
	return &EquipmentService{
		repo:       repo,
		policyRepo: policyRepo,
		references: references,
		logger:     logger.With().Str("service", "equipment").Logger(),
	}
}

// Add assigns a device after confirming it at the inventory service with the caller's authorization.
func (s *EquipmentService) Add(ctx context.Context, policyID, tenantID uuid.UUID, authorization string, req AddEquipmentRequest) (*domain.InsuredEquipment, error) {
	if req.EquipmentID == "" {
		return nil, domain.Invalid("Gerät ist erforderlich")
	}
	equipmentID, err := parseReference(req.EquipmentID, "Gerät")
	if err != nil {
		return nil, err
	}
	if !domain.ValidAmount(req.InsuredValue) {
		return nil, domain.Invalid("Der Versicherungswert ist ungültig")
	}
	if _, err := s.policyRepo.GetByID(ctx, policyID, tenantID); err != nil {
		return nil, err
	}
	name, err := s.references.Equipment(ctx, authorization, tenantID, equipmentID)
	if err != nil {
		return nil, err
	}

	eq := &domain.InsuredEquipment{
		ID:            uuid.New(),
		PolicyID:      policyID,
		TenantID:      tenantID,
		EquipmentID:   equipmentID,
		EquipmentName: name,
		InsuredValue:  req.InsuredValue,
	}
	if err := s.repo.Add(ctx, eq); err != nil {
		return nil, err
	}

	s.logger.Info().Str("policy_id", policyID.String()).Str("equipment_id", equipmentID.String()).Msg("insured equipment added")
	return eq, nil
}

func (s *EquipmentService) ListByPolicy(ctx context.Context, policyID, tenantID uuid.UUID, filter domain.EquipmentFilter) ([]*domain.InsuredEquipment, int64, error) {
	if _, err := s.policyRepo.GetByID(ctx, policyID, tenantID); err != nil {
		return nil, 0, err
	}
	return s.repo.ListByPolicy(ctx, policyID, tenantID, filter)
}

// Remove deletes the assignment identified by its own ID, not by the device ID.
func (s *EquipmentService) Remove(ctx context.Context, id, policyID, tenantID uuid.UUID) error {
	if err := s.repo.Remove(ctx, id, policyID, tenantID); err != nil {
		return err
	}
	s.logger.Info().Str("policy_id", policyID.String()).Str("insured_equipment_id", id.String()).Msg("insured equipment removed")
	return nil
}
