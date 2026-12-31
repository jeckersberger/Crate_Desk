package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// DashboardRepo berechnet Kennzahlen.
type DashboardRepo struct {
	pool *pgxpool.Pool
}

func NewDashboardRepo(pool *pgxpool.Pool) *DashboardRepo {
	return &DashboardRepo{pool: pool}
}

func (r *DashboardRepo) Stats(ctx context.Context, tenantID uuid.UUID, today string) (*domain.DashboardStats, error) {
	s := &domain.DashboardStats{}
	err := r.pool.QueryRow(ctx, `
		WITH plans AS (
			SELECT COUNT(*) AS total,
				COUNT(*) FILTER (WHERE is_active) AS active,
				COUNT(*) FILTER (WHERE is_active AND next_due_at <= $2::date) AS due
			FROM maintenance_schedules WHERE tenant_id = $1
		), tasks AS (
			SELECT COUNT(*) AS open,
				COUNT(*) FILTER (WHERE due_date < $2::date) AS overdue,
				COUNT(*) FILTER (WHERE task_type = 'repair' AND status = 'pending') AS repairs_pending,
				COUNT(*) FILTER (WHERE task_type = 'repair' AND status = 'in_progress') AS repairs_in_progress
			FROM maintenance_tasks WHERE tenant_id = $1 AND status IN ('pending', 'in_progress')
		), tests AS (
			SELECT COUNT(*) AS total,
				COUNT(*) FILTER (WHERE check_date >= date_trunc('month', $2::date)
					AND check_date < date_trunc('month', $2::date) + INTERVAL '1 month') AS this_month
			FROM echeck_records WHERE tenant_id = $1
		), latest AS (`+latestEChecks+`)
		SELECT plans.total, plans.active, plans.due, tasks.open, tasks.overdue,
			tasks.repairs_pending, tasks.repairs_in_progress, tests.this_month, tests.total,
			(SELECT COUNT(*) FROM latest WHERE next_check_date < $2::date)
		FROM plans, tasks, tests`, tenantID, today,
	).Scan(&s.TotalPlans, &s.ActivePlans, &s.PlansDue, &s.TasksOpen, &s.TasksOverdue,
		&s.RepairsPending, &s.RepairsInProgress, &s.TestsThisMonth, &s.TestsTotal, &s.TestsOverdue)
	if err != nil {
		return nil, fmt.Errorf("dashboard_repo: stats: %w", err)
	}

	return s, nil
}

var _ domain.DashboardRepository = (*DashboardRepo)(nil)
