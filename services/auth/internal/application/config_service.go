package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// ConfigService handles tenant configuration key-value management.
type ConfigService struct {
	configRepo domain.TenantConfigRepository
	logger     zerolog.Logger
	smtp       *SMTPService
}

func (s *ConfigService) SetSMTP(service *SMTPService) { s.smtp = service }
func (s *ConfigService) smtpEntry(ctx context.Context, tenant uuid.UUID) (*domain.TenantConfig, error) {
	entry := &domain.TenantConfig{TenantID: tenant, Key: "email.smtp", Value: json.RawMessage(`{"password_set":false,"configured":false}`)}
	if s.smtp != nil {
		public, err := s.smtp.Get(ctx, tenant)
		if err != nil {
			return nil, err
		}
		entry.Value, _ = json.Marshal(public)
	}
	return entry, nil
}

// NewConfigService creates a new ConfigService.
func NewConfigService(configRepo domain.TenantConfigRepository, logger zerolog.Logger) *ConfigService {
	return &ConfigService{
		configRepo: configRepo,
		logger:     logger,
	}
}

// GetAll returns all config entries for a tenant.
func (s *ConfigService) GetAll(ctx context.Context, tenantID uuid.UUID) ([]*domain.TenantConfig, error) {
	configs, err := s.configRepo.GetAll(ctx, tenantID)
	if err != nil {
		s.logger.Error().Err(err).Str("tenant_id", tenantID.String()).Msg("failed to get all configs")
		return nil, fmt.Errorf("config retrieval failed: %w", err)
	}
	clean := make([]*domain.TenantConfig, 0, len(configs)+1)
	for _, c := range configs {
		if c.Key != "email.smtp" {
			clean = append(clean, c)
		}
	}
	masked, err := s.smtpEntry(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	clean = append(clean, masked)
	return clean, nil
}

// Get returns a single config entry by tenant and key.
func (s *ConfigService) Get(ctx context.Context, tenantID uuid.UUID, key string) (*domain.TenantConfig, error) {
	if key == "email.smtp" {
		return s.smtpEntry(ctx, tenantID)
	}
	config, err := s.configRepo.Get(ctx, tenantID, key)
	if err != nil {
		if key == "modules.enabled" && errors.Is(err, apperrors.ErrNotFound) {
			return &domain.TenantConfig{
				TenantID: tenantID,
				Key:      key,
				Value:    json.RawMessage(`["warehouse","projects","finance"]`),
			}, nil
		}
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Str("key", key).
			Msg("failed to get config")
		return nil, fmt.Errorf("config retrieval failed: %w", err)
	}
	return config, nil
}

// Modules returns the modules a company has chosen, or nil if it never did.
func (s *ConfigService) Modules(ctx context.Context, tenantID uuid.UUID) (json.RawMessage, error) {
	config, err := s.configRepo.Get(ctx, tenantID, "modules.enabled")
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("modules: %w", err)
	}
	return config.Value, nil
}

// Set creates or updates a config value for a tenant.
func (s *ConfigService) Set(ctx context.Context, tenantID uuid.UUID, key string, value json.RawMessage) error {
	if key == "email.smtp" {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die SMTP-Einstellungen können nur über die E-Mail-Einstellungen geändert werden.")
	}
	if key == "" {
		return fmt.Errorf("config key must not be empty")
	}

	if err := s.configRepo.Set(ctx, tenantID, key, value); err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Str("key", key).
			Msg("failed to set config")
		return fmt.Errorf("config update failed: %w", err)
	}

	s.logger.Info().
		Str("tenant_id", tenantID.String()).
		Str("key", key).
		Msg("config updated")
	return nil
}

// Delete removes a config entry for a tenant.
func (s *ConfigService) Delete(ctx context.Context, tenantID uuid.UUID, key string) error {
	if key == "email.smtp" {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die SMTP-Einstellungen können nur über die E-Mail-Einstellungen geändert werden.")
	}
	if err := s.configRepo.Delete(ctx, tenantID, key); err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Str("key", key).
			Msg("failed to delete config")
		return fmt.Errorf("config deletion failed: %w", err)
	}

	s.logger.Info().
		Str("tenant_id", tenantID.String()).
		Str("key", key).
		Msg("config deleted")
	return nil
}
