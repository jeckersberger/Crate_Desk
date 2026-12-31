package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type missingConfigRepo struct{}

func (missingConfigRepo) Get(context.Context, uuid.UUID, string) (*domain.TenantConfig, error) {
	return nil, apperrors.ErrNotFound
}
func (missingConfigRepo) GetAll(context.Context, uuid.UUID) ([]*domain.TenantConfig, error) {
	return nil, nil
}
func (missingConfigRepo) Set(context.Context, uuid.UUID, string, json.RawMessage) error { return nil }
func (missingConfigRepo) Delete(context.Context, uuid.UUID, string) error               { return nil }

func TestConfigServiceGetMissingModulesReturnsLegacyDefault(t *testing.T) {
	tenantID := uuid.New()
	service := NewConfigService(missingConfigRepo{}, zerolog.Nop())

	entry, err := service.Get(context.Background(), tenantID, "modules.enabled")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if entry.TenantID != tenantID || entry.Key != "modules.enabled" {
		t.Fatalf("Get() entry = %#v", entry)
	}
	if string(entry.Value) != `["warehouse","projects","finance"]` {
		t.Fatalf("Get() value = %s", entry.Value)
	}
}

func TestModulesNeverChosen(t *testing.T) {
	modules, err := NewConfigService(missingConfigRepo{}, zerolog.Nop()).Modules(t.Context(), uuid.New())
	if err != nil || modules != nil {
		t.Fatalf("Modules() = %s, %v", modules, err)
	}
}

func TestConfigServiceGetMissingUnknownKeyStillReturnsNotFound(t *testing.T) {
	service := NewConfigService(missingConfigRepo{}, zerolog.Nop())

	_, err := service.Get(context.Background(), uuid.New(), "unknown")
	if !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("Get() error = %v, want ErrNotFound", err)
	}
}
