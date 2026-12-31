package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// CostRepo implements domain.TransportCostRepository using PostgreSQL.
type CostRepo struct {
	pool *pgxpool.Pool
}

// NewCostRepo creates a new CostRepo.
func NewCostRepo(pool *pgxpool.Pool) *CostRepo {
	return &CostRepo{pool: pool}
}

func scanCost(row pgx.Row) (*domain.TransportCost, error) {
	c := &domain.TransportCost{}
	if err := row.Scan(&c.ID, &c.TenantID, &c.OrderID, &c.CostType, &c.AmountCents, &c.Notes, &c.CreatedAt); err != nil {
		return nil, err
	}
	return c, nil
}

// Create inserts a new transport cost record.
func (r *CostRepo) Create(ctx context.Context, cost *domain.TransportCost) error {
	err := conn(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO transport_costs (id, tenant_id, order_id, cost_type, amount_cents, notes)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`,
		cost.ID, cost.TenantID, cost.OrderID, cost.CostType, cost.AmountCents, nilIfEmpty(cost.Notes),
	).Scan(&cost.CreatedAt)
	if err != nil {
		return fmt.Errorf("cost_repo: create: %w", err)
	}
	return nil
}

// Delete removes a cost entry from its order.
func (r *CostRepo) Delete(ctx context.Context, id, orderID, tenantID uuid.UUID) error {
	tag, err := conn(ctx, r.pool).Exec(ctx,
		`DELETE FROM transport_costs WHERE id = $1 AND order_id = $2 AND tenant_id = $3`, id, orderID, tenantID)
	if err != nil {
		return fmt.Errorf("cost_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrCostNotFound
	}
	return nil
}

// ListByOrder returns all cost entries for a given transport order.
func (r *CostRepo) ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportCost, error) {
	rows, err := conn(ctx, r.pool).Query(ctx, `
		SELECT id, tenant_id, order_id, cost_type, amount_cents, COALESCE(notes, ''), created_at
		FROM transport_costs WHERE order_id = $1 AND tenant_id = $2 ORDER BY created_at DESC, id`, orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("cost_repo: list_by_order: %w", err)
	}
	items, err := collect(rows, scanCost)
	if err != nil {
		return nil, fmt.Errorf("cost_repo: list_by_order: %w", err)
	}
	return items, nil
}

// Ensure interface compliance at compile time.
var _ domain.TransportCostRepository = (*CostRepo)(nil)
