package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

const selectDefinition = `
	SELECT d.id, d.tenant_id, d.name, d.description, d.steps, d.is_active,
		(SELECT COUNT(*) FROM workflow_instances i WHERE i.definition_id = d.id AND i.tenant_id = d.tenant_id),
		d.created_by, d.created_at, d.updated_at
	FROM workflow_definitions d`

// DefinitionRepo implements domain.WorkflowDefinitionRepository using PostgreSQL.
type DefinitionRepo struct {
	pool *pgxpool.Pool
}

// NewDefinitionRepo creates a new DefinitionRepo.
func NewDefinitionRepo(pool *pgxpool.Pool) *DefinitionRepo {
	return &DefinitionRepo{pool: pool}
}

func scanDefinition(row pgx.Row) (*domain.WorkflowDefinition, error) {
	d := &domain.WorkflowDefinition{}
	err := row.Scan(&d.ID, &d.TenantID, &d.Name, &d.Description, &d.Steps, &d.IsActive,
		&d.InstanceCount, &d.CreatedBy, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

// Create inserts a new workflow definition record.
func (r *DefinitionRepo) Create(ctx context.Context, def *domain.WorkflowDefinition) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO workflow_definitions (id, tenant_id, name, description, steps, is_active, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at, updated_at`,
		def.ID, def.TenantID, def.Name, def.Description, def.Steps, def.IsActive, def.CreatedBy,
	).Scan(&def.CreatedAt, &def.UpdatedAt)
	if err != nil {
		return fmt.Errorf("definition_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a workflow definition by its primary key within a tenant scope.
func (r *DefinitionRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.WorkflowDefinition, error) {
	d, err := scanDefinition(r.pool.QueryRow(ctx, selectDefinition+` WHERE d.id = $1 AND d.tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrDefinitionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("definition_repo: get_by_id: %w", err)
	}
	return d, nil
}

// List returns a page of the tenant's definitions, active ones first, plus the total count.
func (r *DefinitionRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.DefinitionFilter) ([]*domain.WorkflowDefinition, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM workflow_definitions WHERE tenant_id = $1`, tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("definition_repo: list count: %w", err)
	}
	rows, err := r.pool.Query(ctx, selectDefinition+`
		WHERE d.tenant_id = $1 ORDER BY d.is_active DESC, lower(d.name), d.id LIMIT $2 OFFSET $3`,
		tenantID, filter.PerPage, (filter.Page-1)*filter.PerPage)
	if err != nil {
		return nil, 0, fmt.Errorf("definition_repo: list query: %w", err)
	}
	defer rows.Close()

	items := []*domain.WorkflowDefinition{}
	for rows.Next() {
		d, err := scanDefinition(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("definition_repo: list scan: %w", err)
		}
		items = append(items, d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("definition_repo: list rows: %w", err)
	}
	return items, total, nil
}

// Update updates an existing workflow definition.
func (r *DefinitionRepo) Update(ctx context.Context, def *domain.WorkflowDefinition) error {
	err := r.pool.QueryRow(ctx, `
		UPDATE workflow_definitions
		SET name = $3, description = $4, steps = $5, is_active = $6, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2
		RETURNING updated_at`,
		def.ID, def.TenantID, def.Name, def.Description, def.Steps, def.IsActive,
	).Scan(&def.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrDefinitionNotFound
	}
	if err != nil {
		return fmt.Errorf("definition_repo: update: %w", err)
	}
	return nil
}

var _ domain.WorkflowDefinitionRepository = (*DefinitionRepo)(nil)
