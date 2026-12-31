package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// RouteAccessRepo implements domain.RouteAccessRepository using PostgreSQL.
type RouteAccessRepo struct {
	pool *pgxpool.Pool
}

// NewRouteAccessRepo creates a new RouteAccessRepo.
func NewRouteAccessRepo(pool *pgxpool.Pool) *RouteAccessRepo {
	return &RouteAccessRepo{pool: pool}
}

// Get returns the encrypted key or nil.
func (r *RouteAccessRepo) Get(ctx context.Context, tenantID uuid.UUID) ([]byte, error) {
	var sealed []byte
	err := conn(ctx, r.pool).QueryRow(ctx, `SELECT sealed_key FROM route_access WHERE tenant_id = $1`, tenantID).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("route_access_repo: get: %w", err)
	}
	return sealed, nil
}

// Save stores or replaces the encrypted key.
func (r *RouteAccessRepo) Save(ctx context.Context, tenantID uuid.UUID, sealed []byte) error {
	if _, err := conn(ctx, r.pool).Exec(ctx, `
		INSERT INTO route_access (tenant_id, sealed_key) VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET sealed_key = EXCLUDED.sealed_key, updated_at = NOW()`, tenantID, sealed); err != nil {
		return fmt.Errorf("route_access_repo: save: %w", err)
	}
	return nil
}

// Delete removes the key; a missing key is not an error.
func (r *RouteAccessRepo) Delete(ctx context.Context, tenantID uuid.UUID) error {
	if _, err := conn(ctx, r.pool).Exec(ctx, `DELETE FROM route_access WHERE tenant_id = $1`, tenantID); err != nil {
		return fmt.Errorf("route_access_repo: delete: %w", err)
	}
	return nil
}

var _ domain.RouteAccessRepository = (*RouteAccessRepo)(nil)
