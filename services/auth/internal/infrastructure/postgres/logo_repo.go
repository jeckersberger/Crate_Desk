package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// LogoRepo implements domain.LogoRepository using PostgreSQL.
type LogoRepo struct {
	pool *pgxpool.Pool
}

// NewLogoRepo creates a new LogoRepo.
func NewLogoRepo(pool *pgxpool.Pool) *LogoRepo {
	return &LogoRepo{pool: pool}
}

const logoColumns = `SELECT l.image, l.content_type, l.width, l.height, l.version, l.updated_at FROM tenant_logos l`

func (r *LogoRepo) one(ctx context.Context, query string, args ...any) (*domain.TenantLogo, error) {
	logo := &domain.TenantLogo{}
	err := r.pool.QueryRow(ctx, query, args...).Scan(&logo.Image, &logo.ContentType, &logo.Width, &logo.Height, &logo.Version, &logo.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("logo_repo: get: %w", err)
	}
	return logo, nil
}

// Get returns the logo of one tenant.
func (r *LogoRepo) Get(ctx context.Context, tenantID uuid.UUID) (*domain.TenantLogo, error) {
	return r.one(ctx, logoColumns+` WHERE l.tenant_id = $1`, tenantID)
}

// GetSole returns the logo while exactly one active tenant exists.
func (r *LogoRepo) GetSole(ctx context.Context) (*domain.TenantLogo, error) {
	return r.one(ctx, logoColumns+` JOIN tenants t ON t.id = l.tenant_id
		WHERE t.is_active AND (SELECT count(*) FROM tenants WHERE is_active) = 1`)
}

// Save replaces the logo of a tenant.
func (r *LogoRepo) Save(ctx context.Context, tenantID uuid.UUID, logo *domain.TenantLogo) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO tenant_logos (tenant_id, image, content_type, width, height, version)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (tenant_id) DO UPDATE SET image = EXCLUDED.image, content_type = EXCLUDED.content_type,
			width = EXCLUDED.width, height = EXCLUDED.height, version = EXCLUDED.version, updated_at = NOW()
		RETURNING updated_at`,
		tenantID, logo.Image, logo.ContentType, logo.Width, logo.Height, logo.Version).Scan(&logo.UpdatedAt)
	if err != nil {
		return fmt.Errorf("logo_repo: save: %w", err)
	}
	return nil
}

// Delete removes the logo of a tenant.
func (r *LogoRepo) Delete(ctx context.Context, tenantID uuid.UUID) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM tenant_logos WHERE tenant_id = $1`, tenantID); err != nil {
		return fmt.Errorf("logo_repo: delete: %w", err)
	}
	return nil
}
