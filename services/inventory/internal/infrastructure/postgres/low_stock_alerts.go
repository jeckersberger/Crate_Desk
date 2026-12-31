package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// LowStockRepo implements domain.LowStockOutbox. It only reads stock, so a
// problem here can never disturb a booking.
type LowStockRepo struct{ pool *pgxpool.Pool }

// NewLowStockRepo creates a LowStockRepo.
func NewLowStockRepo(pool *pgxpool.Pool) *LowStockRepo { return &LowStockRepo{pool: pool} }

// lowStockLock keeps two running copies of the service from doing the same work.
const lowStockLock = 5_050_001

// Refresh implements domain.LowStockOutbox.
func (r *LowStockRepo) Refresh(ctx context.Context) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, lowStockLock).Scan(&mine); err != nil || !mine {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE low_stock_alerts a SET closed_at = NOW()
			 WHERE a.closed_at IS NULL AND NOT EXISTS (
			       SELECT 1 FROM low_stock l
			        WHERE l.tenant_id = a.tenant_id AND l.equipment_id = a.equipment_id
			          AND l.warehouse_id IS NOT DISTINCT FROM a.warehouse_id)`); err != nil {
			return fmt.Errorf("close recovered shortages: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO low_stock_alerts(id, tenant_id, equipment_id, warehouse_id, quantity, minimum_stock)
			SELECT gen_random_uuid(), tenant_id, equipment_id, warehouse_id, quantity, minimum_stock FROM low_stock
			ON CONFLICT DO NOTHING`); err != nil {
			return fmt.Errorf("open shortages: %w", err)
		}
		return nil
	})
}

// Claim implements domain.LowStockOutbox. Claimed shortages return after a
// growing pause of at most one hour unless they are marked as notified.
func (r *LowStockRepo) Claim(ctx context.Context) ([]domain.LowStockAlert, error) {
	rows, err := r.pool.Query(ctx, `
		WITH company AS (
			SELECT tenant_id FROM low_stock_alerts
			 WHERE notified_at IS NULL AND closed_at IS NULL AND next_attempt_at <= NOW()
			 ORDER BY next_attempt_at, tenant_id LIMIT 1
		), waiting AS (
			SELECT a.id FROM low_stock_alerts a JOIN company c ON c.tenant_id = a.tenant_id
			 WHERE a.notified_at IS NULL AND a.closed_at IS NULL AND a.next_attempt_at <= NOW()
			 FOR UPDATE OF a SKIP LOCKED
		), claimed AS (
			UPDATE low_stock_alerts a
			   SET attempts = a.attempts + 1, next_attempt_at = NOW() + LEAST(60, POWER(2, LEAST(a.attempts, 6))) * INTERVAL '1 minute'
			  FROM waiting w WHERE a.id = w.id
			RETURNING a.id, a.tenant_id, a.equipment_id, a.warehouse_id
		)
		SELECT c.id, c.tenant_id, c.equipment_id, c.warehouse_id, e.name, e.unit,
		       COALESCE((SELECT MAX(p.warehouse_name) FROM stock_places p WHERE p.tenant_id = c.tenant_id AND p.warehouse_id = c.warehouse_id), ''),
		       l.quantity, l.minimum_stock
		  FROM claimed c
		  JOIN equipment e ON e.tenant_id = c.tenant_id AND e.id = c.equipment_id
		  JOIN low_stock l ON l.tenant_id = c.tenant_id AND l.equipment_id = c.equipment_id AND l.warehouse_id IS NOT DISTINCT FROM c.warehouse_id
		 ORDER BY lower(e.name), c.id`)
	if err != nil {
		return nil, fmt.Errorf("claim shortages: %w", err)
	}
	alerts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.LowStockAlert])
	if err != nil {
		return nil, fmt.Errorf("claim shortages: %w", err)
	}
	return alerts, nil
}

// MarkNotified implements domain.LowStockOutbox.
func (r *LowStockRepo) MarkNotified(ctx context.Context, ids []uuid.UUID) error {
	if _, err := r.pool.Exec(ctx, `UPDATE low_stock_alerts SET notified_at = NOW() WHERE id = ANY($1) AND notified_at IS NULL`, ids); err != nil {
		return fmt.Errorf("mark shortages: %w", err)
	}
	return nil
}
