package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// CheckNoticeRepo implements domain.CheckNoticeRepository.
type CheckNoticeRepo struct {
	pool *pgxpool.Pool
}

func NewCheckNoticeRepo(pool *pgxpool.Pool) *CheckNoticeRepo {
	return &CheckNoticeRepo{pool: pool}
}

// ChecksDue zählt je Gerät nur die letzte vollständige Prüfung (wie latestEChecks).
func (r *CheckNoticeRepo) ChecksDue(ctx context.Context, day string) ([]domain.ChecksDue, error) {
	rows, err := r.pool.Query(ctx, `
		WITH latest AS (
			SELECT DISTINCT ON (tenant_id, equipment_id) tenant_id, next_check_date FROM echeck_records
			WHERE result <> 'pending' ORDER BY tenant_id, equipment_id, check_date DESC, created_at DESC
		), checks AS (
			SELECT tenant_id, next_check_date::date AS due, TRUE AS echeck FROM latest
			UNION ALL
			SELECT tenant_id, next_due_at::date, FALSE FROM maintenance_schedules WHERE is_active
		)
		SELECT tenant_id,
			COUNT(*) FILTER (WHERE echeck AND due <= $1::date),
			COUNT(*) FILTER (WHERE NOT echeck AND due <= $1::date),
			COUNT(*) FILTER (WHERE due > $1::date),
			COUNT(*) FILTER (WHERE due = $1::date + $2::int)
		FROM checks WHERE due <= $1::date + $2::int
		GROUP BY tenant_id ORDER BY tenant_id`, day, domain.ChecksDueSoon)
	if err != nil {
		return nil, fmt.Errorf("check_notice_repo: due: %w", err)
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.ChecksDue])
	if err != nil {
		return nil, fmt.Errorf("check_notice_repo: scan: %w", err)
	}
	return due, nil
}

var _ domain.CheckNoticeRepository = (*CheckNoticeRepo)(nil)
