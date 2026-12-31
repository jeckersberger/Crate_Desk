package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

const selectInstance = `
	SELECT i.id, i.definition_id, d.name, i.tenant_id, i.reference_id, COALESCE(i.reference_type, ''),
		i.reference_label, i.steps, i.current_step, i.status, i.revision, COALESCE(i.notes, ''),
		i.started_by, i.started_by_name, i.started_at, i.completed_at
	FROM workflow_instances i
	JOIN workflow_definitions d ON d.id = i.definition_id AND d.tenant_id = i.tenant_id`

// InstanceRepo implements domain.WorkflowInstanceRepository using PostgreSQL.
type InstanceRepo struct {
	pool *pgxpool.Pool
}

// NewInstanceRepo creates a new InstanceRepo.
func NewInstanceRepo(pool *pgxpool.Pool) *InstanceRepo {
	return &InstanceRepo{pool: pool}
}

func scanInstance(row pgx.Row) (*domain.WorkflowInstance, error) {
	i := &domain.WorkflowInstance{}
	err := row.Scan(&i.ID, &i.DefinitionID, &i.DefinitionName, &i.TenantID, &i.ReferenceID, &i.ReferenceType,
		&i.ReferenceLabel, &i.Steps, &i.CurrentStep, &i.Status, &i.Revision, &i.Notes,
		&i.StartedBy, &i.StartedByName, &i.StartedAt, &i.CompletedAt)
	return i, err
}

// Create stores the instance and its first history entry in one transaction.
func (r *InstanceRepo) Create(ctx context.Context, inst *domain.WorkflowInstance, action *domain.WorkflowAction) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO workflow_instances (
				id, definition_id, tenant_id, reference_id, reference_type, reference_label,
				steps, current_step, status, revision, started_by, started_by_name, notes
			) VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11, $12, NULLIF($13, ''))
			RETURNING started_at`,
			inst.ID, inst.DefinitionID, inst.TenantID, inst.ReferenceID, inst.ReferenceType, inst.ReferenceLabel,
			inst.Steps, inst.CurrentStep, inst.Status, inst.Revision, inst.StartedBy, inst.StartedByName, inst.Notes,
		).Scan(&inst.StartedAt)
		if err != nil {
			return err
		}
		return insertAction(ctx, tx, inst.ID, inst.TenantID, action)
	})
	if err != nil {
		return fmt.Errorf("instance_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a workflow instance and its history within a tenant scope.
func (r *InstanceRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.WorkflowInstance, error) {
	inst, err := scanInstance(r.pool.QueryRow(ctx, selectInstance+` WHERE i.id = $1 AND i.tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrInstanceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("instance_repo: get_by_id: %w", err)
	}
	rows, err := r.pool.Query(ctx, `
		SELECT a.id, a.step, a.action, a.performed_by, a.performed_by_name, COALESCE(a.comment, ''), a.created_at
		FROM workflow_actions a
		JOIN workflow_instances i ON i.id = a.instance_id
		WHERE a.instance_id = $1 AND i.tenant_id = $2
		ORDER BY a.created_at, a.id`, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("instance_repo: get history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var a domain.WorkflowAction
		if err := rows.Scan(&a.ID, &a.Step, &a.Action, &a.PerformedBy, &a.PerformedByName, &a.Comment, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("instance_repo: scan history: %w", err)
		}
		inst.Actions = append(inst.Actions, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("instance_repo: read history: %w", err)
	}
	return inst, nil
}

// List returns a page of instances without their history, newest first, plus the total count.
func (r *InstanceRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.InstanceFilter) ([]*domain.WorkflowInstance, int64, error) {
	conditions := []string{"i.tenant_id = $1"}
	args := []any{tenantID}
	add := func(column string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if filter.DefinitionID != nil {
		add("i.definition_id", *filter.DefinitionID)
	}
	if filter.ReferenceID != nil {
		add("i.reference_id", *filter.ReferenceID)
	}
	if filter.Status != nil {
		add("i.status", *filter.Status)
	}
	where := " WHERE " + strings.Join(conditions, " AND ")

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM workflow_instances i`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("instance_repo: list count: %w", err)
	}
	page := fmt.Sprintf(` ORDER BY i.started_at DESC, i.id LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	rows, err := r.pool.Query(ctx, selectInstance+where+page, append(args, filter.PerPage, (filter.Page-1)*filter.PerPage)...)
	if err != nil {
		return nil, 0, fmt.Errorf("instance_repo: list query: %w", err)
	}
	defer rows.Close()

	items := []*domain.WorkflowInstance{}
	for rows.Next() {
		inst, err := scanInstance(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("instance_repo: list scan: %w", err)
		}
		items = append(items, inst)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("instance_repo: list rows: %w", err)
	}
	return items, total, nil
}

// Update stores the new state and its history entry in one transaction. The
// revision check makes concurrent actions on the same step fail except for one.
func (r *InstanceRepo) Update(ctx context.Context, inst *domain.WorkflowInstance, action *domain.WorkflowAction) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE workflow_instances
			SET current_step = $4, status = $5, completed_at = $6, revision = revision + 1
			WHERE id = $1 AND tenant_id = $2 AND revision = $3`,
			inst.ID, inst.TenantID, inst.Revision, inst.CurrentStep, inst.Status, inst.CompletedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrRevisionConflict
		}
		return insertAction(ctx, tx, inst.ID, inst.TenantID, action)
	})
	if err != nil {
		return fmt.Errorf("instance_repo: update: %w", err)
	}
	inst.Revision++
	return nil
}

// AddAction appends a history entry without changing the instance.
func (r *InstanceRepo) AddAction(ctx context.Context, instanceID uuid.UUID, tenantID uuid.UUID, action *domain.WorkflowAction) error {
	if err := insertAction(ctx, r.pool, instanceID, tenantID, action); err != nil {
		return fmt.Errorf("instance_repo: add action: %w", err)
	}
	return nil
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// insertAction only writes if the instance belongs to the tenant, because the
// history table has no tenant column of its own.
func insertAction(ctx context.Context, db rowQuerier, instanceID, tenantID uuid.UUID, a *domain.WorkflowAction) error {
	err := db.QueryRow(ctx, `
		INSERT INTO workflow_actions (id, instance_id, step, action, performed_by, performed_by_name, comment)
		SELECT $1, i.id, $4, $5, $6, $7, NULLIF($8, '')
		FROM workflow_instances i WHERE i.id = $2 AND i.tenant_id = $3
		RETURNING created_at`,
		a.ID, instanceID, tenantID, a.Step, a.Action, a.PerformedBy, a.PerformedByName, a.Comment,
	).Scan(&a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrInstanceNotFound
	}
	return err
}

var _ domain.WorkflowInstanceRepository = (*InstanceRepo)(nil)
