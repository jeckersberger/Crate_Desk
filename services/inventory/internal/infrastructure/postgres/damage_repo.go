package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// openDamages compares the reported damage with the stock that is still blocked.
// Blocked units are assigned to reports with an open repair first, then to
// reports without a task (newest first) and last to finished repairs. Reports
// beyond the blocked stock were settled by a stock correction. Repairs created
// without a report cover blocked units as well.
const openDamages = `
	WITH blocked AS (
		SELECT id, name, quantity_blocked FROM equipment WHERE tenant_id=$1 AND is_active AND quantity_blocked>0
	), reports AS (
		SELECT h.equipment_id, (h.details->'command'->>'operation_id')::uuid AS operation_id, '` + domain.DamageFromReturn + `' AS origin,
			(h.details->'command'->>'quantity')::bigint AS quantity, COALESCE(h.details->'command'->>'notes','') AS notes,
			(h.details->'command'->>'project_id')::uuid AS project_id, h.created_at
		FROM equipment_history h JOIN blocked b ON b.id=h.equipment_id
		WHERE h.tenant_id=$1 AND h.action='rental.checkin' AND h.details->'command'->>'disposition'='damaged'
		UNION ALL
		SELECT h.equipment_id, (h.details->>'operation_id')::uuid, '` + domain.DamageFromWarehouse + `',
			(h.details->>'quantity')::bigint, COALESCE(h.details->>'reason',''), NULL, h.created_at
		FROM equipment_history h JOIN blocked b ON b.id=h.equipment_id
		WHERE h.tenant_id=$1 AND h.action IN ('warehouse.block_stock','warehouse.receive_stock') AND h.details->>'stock_class'='blocked'
	), other_repairs AS (
		SELECT equipment_id, SUM(quantity) AS quantity FROM equipment_holds h
		WHERE tenant_id=$1 AND source='` + domain.HoldRepair + `' AND released_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM reports r WHERE r.equipment_id=h.equipment_id AND r.operation_id=h.reference_id)
		GROUP BY equipment_id
	), ranked AS (
		SELECT r.*, CASE WHEN h.reference_id IS NULL THEN 1 WHEN h.released_at IS NULL THEN 0 ELSE 2 END AS rank,
			CASE WHEN h.released_at IS NULL THEN COALESCE(h.quantity,r.quantity) ELSE r.quantity END AS units
		FROM reports r LEFT JOIN equipment_holds h ON h.tenant_id=$1 AND h.equipment_id=r.equipment_id AND h.reference_id=r.operation_id
	), assigned AS (
		SELECT r.*, b.name, b.quantity_blocked - COALESCE(o.quantity,0) + r.units - SUM(r.units) OVER (
			PARTITION BY r.equipment_id ORDER BY r.rank, r.created_at DESC, r.operation_id ROWS UNBOUNDED PRECEDING) AS remaining
		FROM ranked r JOIN blocked b ON b.id=r.equipment_id
		LEFT JOIN other_repairs o ON o.equipment_id=r.equipment_id
	)
	SELECT operation_id, equipment_id, name, origin, LEAST(quantity,remaining)::int, notes, project_id, created_at
	FROM assigned WHERE rank=1 AND remaining>0 ORDER BY created_at DESC, operation_id LIMIT 200`

// OpenDamages lists blocked damage without a workshop task, newest first.
func (r *RentalRepo) OpenDamages(ctx context.Context, tenant uuid.UUID) ([]domain.OpenDamage, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	rows, err := r.pool.Query(ctx, openDamages, tenant)
	if err != nil {
		return nil, fmt.Errorf("damage_repo: %w", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (d domain.OpenDamage, err error) {
		err = row.Scan(&d.OperationID, &d.EquipmentID, &d.EquipmentName, &d.Origin, &d.Quantity, &d.Notes, &d.ProjectID, &d.ReportedAt)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("damage_repo: %w", err)
	}
	if result == nil {
		result = []domain.OpenDamage{}
	}
	return result, nil
}
