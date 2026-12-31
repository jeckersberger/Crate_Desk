package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// LogoService manages the company logo of a tenant.
type LogoService struct {
	repo   domain.LogoRepository
	logger zerolog.Logger
}

// NewLogoService creates a new LogoService.
func NewLogoService(repo domain.LogoRepository, logger zerolog.Logger) *LogoService {
	return &LogoService{repo: repo, logger: logger}
}

// Get returns the logo of the tenant or nil.
func (s *LogoService) Get(ctx context.Context, tenantID uuid.UUID) (*domain.TenantLogo, error) {
	return s.repo.Get(ctx, tenantID)
}

// Public returns the logo for the login page. With several companies on one
// installation it stays empty, so nobody learns who else works here.
func (s *LogoService) Public(ctx context.Context) (*domain.TenantLogo, error) {
	return s.repo.GetSole(ctx)
}

// Save checks and re-encodes the upload before storing it.
func (s *LogoService) Save(ctx context.Context, tenantID uuid.UUID, data []byte) (*domain.TenantLogo, error) {
	logo, err := normalizeLogo(data)
	if err != nil {
		return nil, err
	}
	if err := s.repo.Save(ctx, tenantID, logo); err != nil {
		return nil, err
	}
	s.logger.Info().Str("tenant_id", tenantID.String()).Msg("company logo updated")
	return logo, nil
}

// Delete removes the logo. Finalised documents keep their own copy.
func (s *LogoService) Delete(ctx context.Context, tenantID uuid.UUID) error {
	return s.repo.Delete(ctx, tenantID)
}
