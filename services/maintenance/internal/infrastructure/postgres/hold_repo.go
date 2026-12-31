package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// lockRows führt alle Vorgänge mit Sperrgrund und Sperrzustand. Ein E-Check gilt
// als Sperrgrund, solange die letzte Prüfung des Geräts nicht bestanden ist;
// "current" kennzeichnet dabei diese letzte Prüfung.
const lockRows = `
	WITH latest AS (` + latestEChecks + `), locks AS (
		SELECT e.equipment_id, '` + domain.LockFailedECheck + `' AS reason, e.id, COALESCE(e.notes, '') AS detail,
			to_char(e.check_date, 'YYYY-MM-DD') AS since,
			e.result = 'failed' AND COALESCE(l.result = 'failed', FALSE) AS needed,
			COALESCE(l.id = e.id, FALSE) AS current, e.hold_active, e.hold_quantity
		FROM echeck_records e LEFT JOIN latest l ON l.equipment_id = e.equipment_id
		WHERE e.tenant_id = $1
		UNION ALL
		SELECT equipment_id, '` + domain.LockOpenRepair + `', id, title,
			to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			task_type = 'repair' AND status IN ('pending', 'in_progress'), TRUE, hold_active, hold_quantity
		FROM maintenance_tasks WHERE tenant_id = $1
	)
	SELECT equipment_id, reason, id, detail, since, needed, hold_active, hold_quantity FROM locks`

// HoldRepo verbindet Reparaturen und E-Checks mit ihren Verleihsperren.
type HoldRepo struct {
	pool *pgxpool.Pool
}

func NewHoldRepo(pool *pgxpool.Pool) *HoldRepo {
	return &HoldRepo{pool: pool}
}

func (r *HoldRepo) query(ctx context.Context, filter string, args ...any) ([]domain.EquipmentLock, error) {
	rows, err := r.pool.Query(ctx, lockRows+filter, args...)
	if err != nil {
		return nil, fmt.Errorf("hold_repo: query: %w", err)
	}
	locks, err := collect(rows, func(row pgx.Row) (domain.EquipmentLock, error) {
		lock := domain.EquipmentLock{Saved: true}
		return lock, row.Scan(&lock.EquipmentID, &lock.Reason, &lock.ReferenceID, &lock.Detail, &lock.Since, &lock.Needed, &lock.Active, &lock.Quantity)
	})
	if err != nil {
		return nil, fmt.Errorf("hold_repo: %w", err)
	}
	return locks, nil
}

func (r *HoldRepo) List(ctx context.Context, tenantID uuid.UUID, equipmentID *uuid.UUID) ([]domain.EquipmentLock, error) {
	return r.query(ctx, `
		WHERE (hold_active OR needed AND current) AND ($2::uuid IS NULL OR equipment_id = $2)
		ORDER BY since DESC, id`, tenantID, equipmentID)
}

func (r *HoldRepo) Find(ctx context.Context, tenantID, referenceID uuid.UUID) (*domain.EquipmentLock, error) {
	locks, err := r.query(ctx, ` WHERE id = $2`, tenantID, referenceID)
	if err != nil {
		return nil, err
	}
	if len(locks) == 0 {
		return nil, domain.ErrHoldNotFound
	}
	return &locks[0], nil
}

// SetActive lässt updated_at unberührt, damit offene Formulare gültig bleiben.
func (r *HoldRepo) SetActive(ctx context.Context, tenantID uuid.UUID, lock domain.EquipmentLock) error {
	table := "maintenance_tasks"
	if lock.Reason == domain.LockFailedECheck {
		table = "echeck_records"
	}
	_, err := r.pool.Exec(ctx, `UPDATE `+table+` SET hold_active = $3, hold_quantity = $4 WHERE id = $1 AND tenant_id = $2`,
		lock.ReferenceID, tenantID, lock.Active, lock.Quantity)
	if err != nil {
		return fmt.Errorf("hold_repo: set_active: %w", err)
	}
	return nil
}

var _ domain.HoldRepository = (*HoldRepo)(nil)
