package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

// CreateRackRequest holds the data needed to create a new rack.
type CreateRackRequest struct {
	ZoneID       uuid.UUID `json:"zone_id"`
	Name         string    `json:"name"`
	Code         string    `json:"code,omitempty"`
	Levels       int       `json:"levels"`
	BaysPerLevel int       `json:"bays_per_level"`
	MaxWeightKg  *int      `json:"max_weight_kg,omitempty"`
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// RackService implements the application-level use cases for racks.
type RackService struct {
	rackRepo domain.RackRepository
	zoneRepo domain.ZoneRepository
	logger   zerolog.Logger
}

// NewRackService constructs a new RackService.
func NewRackService(
	rackRepo domain.RackRepository,
	zoneRepo domain.ZoneRepository,

	logger zerolog.Logger,
) *RackService {
	return &RackService{
		rackRepo: rackRepo,
		zoneRepo: zoneRepo,

		logger: logger.With().Str("service", "rack").Logger(),
	}
}

// Create validates the request and persists a new rack.
func (s *RackService) Create(
	ctx context.Context,
	tenantID uuid.UUID,
	req CreateRackRequest,
) (*domain.Rack, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("rack name is required")
	}
	if req.ZoneID == uuid.Nil {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte die Zone für das Regal auswählen.")
	}

	parent, err := s.zoneRepo.GetByID(ctx, req.ZoneID, tenantID)
	if err != nil {
		return nil, err
	}
	if parent == nil || parent.TenantID != tenantID {
		return nil, domain.ErrZoneNotFound
	}

	levels := req.Levels
	if levels < 1 {
		levels = 4
	}
	baysPerLevel := req.BaysPerLevel
	if baysPerLevel < 1 {
		baysPerLevel = 6
	}

	rack := &domain.Rack{
		ID:           uuid.New(),
		ZoneID:       req.ZoneID,
		TenantID:     tenantID,
		Name:         req.Name,
		Code:         req.Code,
		Levels:       levels,
		BaysPerLevel: baysPerLevel,
		MaxWeightKg:  req.MaxWeightKg,
		CreatedAt:    time.Now(),
	}

	if err := s.rackRepo.Create(ctx, rack); err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to create rack")
		return nil, fmt.Errorf("create rack: %w", err)
	}

	s.logger.Info().
		Str("rack_id", rack.ID.String()).
		Str("tenant_id", tenantID.String()).
		Msg("rack created")

	return rack, nil
}

// List returns all racks for a tenant.
func (s *RackService) List(
	ctx context.Context,
	tenantID uuid.UUID,
) ([]*domain.Rack, error) {
	racks, err := s.rackRepo.List(ctx, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to list racks")
		return nil, fmt.Errorf("list racks: %w", err)
	}
	return racks, nil
}

// UpdateRackRequest holds optional fields for changing a rack.
type UpdateRackRequest struct {
	Name         *string `json:"name,omitempty"`
	Code         *string `json:"code,omitempty"`
	Levels       *int    `json:"levels,omitempty"`
	BaysPerLevel *int    `json:"bays_per_level,omitempty"`
	MaxWeightKg  *int    `json:"max_weight_kg,omitempty"`
}

// Update changes a rack. It stays in its zone.
func (s *RackService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateRackRequest) (*domain.Rack, error) {
	current, err := s.rackRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	next := *current
	assign(&next.Name, req.Name)
	assign(&next.Code, req.Code)
	assign(&next.Levels, req.Levels)
	assign(&next.BaysPerLevel, req.BaysPerLevel)
	if req.MaxWeightKg != nil {
		next.MaxWeightKg = req.MaxWeightKg
	}
	next.Name, next.Code = strings.TrimSpace(next.Name), strings.TrimSpace(next.Code)
	if next.Name == "" || !validLabel(next.Name, 255) || !validLabel(next.Code, 50) {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte einen Namen für das Regal angeben (höchstens 255 Zeichen, Kürzel höchstens 50).")
	}
	if next.Levels < 1 || next.Levels > 1000 || next.BaysPerLevel < 1 || next.BaysPerLevel > 1000 || next.MaxWeightKg != nil && *next.MaxWeightKg < 0 {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Ebenen und Fächer müssen zwischen 1 und 1000 liegen, die Traglast darf nicht negativ sein.")
	}
	if err := s.rackRepo.Update(ctx, &next); err != nil {
		return nil, fmt.Errorf("update rack: %w", err)
	}
	s.logger.Info().Str("rack_id", id.String()).Str("tenant_id", tenantID.String()).Msg("rack updated")
	return &next, nil
}
