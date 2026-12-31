package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// TenantLogo is the company logo as re-encoded by this service.
type TenantLogo struct {
	Image       []byte    `json:"-"`
	ContentType string    `json:"content_type"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Version     string    `json:"version"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// LogoRepository defines persistence operations for company logos.
// Reading without a stored logo returns nil and no error.
type LogoRepository interface {
	Get(ctx context.Context, tenantID uuid.UUID) (*TenantLogo, error)
	// GetSole returns the logo only while exactly one active tenant exists.
	GetSole(ctx context.Context) (*TenantLogo, error)
	Save(ctx context.Context, tenantID uuid.UUID, logo *TenantLogo) error
	Delete(ctx context.Context, tenantID uuid.UUID) error
}
