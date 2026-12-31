package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// AutomationRepo implements domain.AutomationRepository using PostgreSQL.
type AutomationRepo struct{ pool *pgxpool.Pool }

func NewAutomationRepo(pool *pgxpool.Pool) *AutomationRepo { return &AutomationRepo{pool: pool} }

func (r *AutomationRepo) Recipients(ctx context.Context, tenantID uuid.UUID, roles []string) ([]uuid.UUID, error) {
	return r.ids(ctx, `SELECT u.id FROM users u JOIN tenants t ON t.id = u.tenant_id
		WHERE u.tenant_id = $1 AND u.role = ANY($2) AND u.is_active AND t.is_active ORDER BY u.id`, tenantID, roles)
}

func (r *AutomationRepo) ActiveTenants(ctx context.Context) ([]uuid.UUID, error) {
	return r.ids(ctx, `SELECT id FROM tenants WHERE is_active ORDER BY id`)
}

func (r *AutomationRepo) ids(ctx context.Context, query string, args ...any) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("automation_repo: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("automation_repo: %w", err)
	}
	return ids, nil
}

var _ domain.AutomationRepository = (*AutomationRepo)(nil)
