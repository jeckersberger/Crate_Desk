package domain

import (
	"context"

	"github.com/google/uuid"
)

// AutomationRepository beantwortet Fragen anderer Dienste, die ohne angemeldeten
// Benutzer arbeiten, etwa für tägliche Hinweise.
type AutomationRepository interface {
	// Recipients nennt die aktiven Benutzer einer Firma mit einer der Rollen.
	Recipients(ctx context.Context, tenantID uuid.UUID, roles []string) ([]uuid.UUID, error)
	// ActiveTenants nennt alle aktiven Firmen.
	ActiveTenants(ctx context.Context) ([]uuid.UUID, error)
}

// TenantToken ist ein kurzlebiger Lesezugang für eine Firma.
type TenantToken struct {
	TenantID    uuid.UUID `json:"tenant_id"`
	AccessToken string    `json:"access_token"`
}
