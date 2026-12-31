package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// OverduePerPerson implements domain.OverdueTaskSource.
func (r *TaskRepo) OverduePerPerson(ctx context.Context, day string) ([]domain.OverdueTaskList, error) {
	rows, err := r.pool.Query(ctx, `SELECT tenant_id, assignee_id, array_agg(title ORDER BY overdue_at, id) FROM tasks
		WHERE status<>'done' AND assignee_id IS NOT NULL AND overdue_at <= $1::date::timestamp AT TIME ZONE 'Europe/Berlin'
		GROUP BY tenant_id, assignee_id ORDER BY tenant_id, assignee_id`, day)
	if err != nil {
		return nil, fmt.Errorf("task_repo: overdue: %w", err)
	}
	lists, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.OverdueTaskList])
	if err != nil {
		return nil, fmt.Errorf("task_repo: scan overdue: %w", err)
	}
	return lists, nil
}

var _ domain.OverdueTaskSource = (*TaskRepo)(nil)
