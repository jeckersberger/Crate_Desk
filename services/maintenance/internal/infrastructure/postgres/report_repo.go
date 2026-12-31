package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// RepairCosts summiert abgeschlossene Reparaturen je Gerät, from und to eingeschlossen.
func (r *TaskRepo) RepairCosts(ctx context.Context, tenantID uuid.UUID, from, to string) ([]domain.RepairCost, error) {
	rows, err := r.pool.Query(ctx, `SELECT equipment_id, COUNT(*), SUM(cost)::bigint FROM maintenance_tasks
		WHERE tenant_id = $1 AND task_type = 'repair' AND status = 'completed'
			AND (completed_at AT TIME ZONE 'Europe/Berlin')::date BETWEEN $2::date AND $3::date
		GROUP BY equipment_id ORDER BY equipment_id`, tenantID, from, to)
	if err != nil {
		return nil, fmt.Errorf("task_repo: repair costs: %w", err)
	}
	costs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c domain.RepairCost, err error) {
		err = row.Scan(&c.EquipmentID, &c.Repairs, &c.Cost)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("task_repo: repair costs: %w", err)
	}
	return costs, nil
}
