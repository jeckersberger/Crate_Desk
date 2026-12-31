package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

type LogRepo struct {
	pool *pgxpool.Pool
}

func NewLogRepo(pool *pgxpool.Pool) *LogRepo {
	return &LogRepo{pool: pool}
}

func scanLog(row pgx.Row) (*domain.MaintenanceLog, error) {
	l := &domain.MaintenanceLog{}
	var notes *string
	if err := row.Scan(&l.ID, &l.TaskID, &l.TenantID, &l.Action, &l.PerformedBy, &notes, &l.CreatedAt); err != nil {
		return nil, err
	}
	l.Notes = text(notes)
	return l, nil
}

func (r *LogRepo) ListByTask(ctx context.Context, taskID uuid.UUID, tenantID uuid.UUID, filter domain.LogFilter) ([]*domain.MaintenanceLog, int64, error) {
	var total int64
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM maintenance_logs WHERE task_id = $1 AND tenant_id = $2`, taskID, tenantID).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("log_repo: list count: %w", err)
	}
	limit, offset := pageBounds(filter.Page, filter.PerPage)
	rows, err := r.pool.Query(ctx, `
		SELECT id, task_id, tenant_id, action, performed_by, notes, created_at
		FROM maintenance_logs WHERE task_id = $1 AND tenant_id = $2
		ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`, taskID, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("log_repo: list query: %w", err)
	}
	items, err := collect(rows, scanLog)
	if err != nil {
		return nil, 0, fmt.Errorf("log_repo: list: %w", err)
	}
	return items, total, nil
}

var _ domain.LogRepository = (*LogRepo)(nil)
