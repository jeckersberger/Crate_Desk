package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// ItemRepo implements domain.TransportItemRepository using PostgreSQL.
type ItemRepo struct {
	pool *pgxpool.Pool
}

// NewItemRepo creates a new ItemRepo.
func NewItemRepo(pool *pgxpool.Pool) *ItemRepo {
	return &ItemRepo{pool: pool}
}

func scanItem(row pgx.Row) (*domain.TransportItem, error) {
	i := &domain.TransportItem{}
	err := row.Scan(&i.ID, &i.TenantID, &i.OrderID, &i.EquipmentID, &i.EquipmentName,
		&i.Quantity, &i.WeightKg, &i.VolumeM3, &i.Notes)
	if err != nil {
		return nil, err
	}
	return i, nil
}

// Create inserts a new transport item record.
func (r *ItemRepo) Create(ctx context.Context, i *domain.TransportItem) error {
	_, err := conn(ctx, r.pool).Exec(ctx, `
		INSERT INTO transport_items (id, tenant_id, order_id, equipment_id, equipment_name, quantity, weight_kg, volume_m3, notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		i.ID, i.TenantID, i.OrderID, i.EquipmentID, nilIfEmpty(i.EquipmentName),
		i.Quantity, i.WeightKg, i.VolumeM3, nilIfEmpty(i.Notes))
	if err != nil {
		return fmt.Errorf("item_repo: create: %w", err)
	}
	return nil
}

// Update stores quantity, measurements and notes of an item.
func (r *ItemRepo) Update(ctx context.Context, i *domain.TransportItem) error {
	tag, err := conn(ctx, r.pool).Exec(ctx, `
		UPDATE transport_items SET quantity = $4, weight_kg = $5, volume_m3 = $6, notes = $7
		WHERE id = $1 AND order_id = $2 AND tenant_id = $3`,
		i.ID, i.OrderID, i.TenantID, i.Quantity, i.WeightKg, i.VolumeM3, nilIfEmpty(i.Notes))
	if err != nil {
		return fmt.Errorf("item_repo: update: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrItemNotFound
	}
	return nil
}

// Delete removes an item from its order.
func (r *ItemRepo) Delete(ctx context.Context, id, orderID, tenantID uuid.UUID) error {
	tag, err := conn(ctx, r.pool).Exec(ctx,
		`DELETE FROM transport_items WHERE id = $1 AND order_id = $2 AND tenant_id = $3`, id, orderID, tenantID)
	if err != nil {
		return fmt.Errorf("item_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrItemNotFound
	}
	return nil
}

// ListByOrder returns all transport items for a given order.
func (r *ItemRepo) ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*domain.TransportItem, error) {
	rows, err := conn(ctx, r.pool).Query(ctx, `
		SELECT id, tenant_id, order_id, equipment_id, COALESCE(equipment_name, ''), COALESCE(quantity, 1),
			weight_kg, volume_m3, COALESCE(notes, '')
		FROM transport_items WHERE order_id = $1 AND tenant_id = $2 ORDER BY equipment_name NULLS LAST, id`, orderID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("item_repo: list_by_order: %w", err)
	}
	items, err := collect(rows, scanItem)
	if err != nil {
		return nil, fmt.Errorf("item_repo: list_by_order: %w", err)
	}
	return items, nil
}

// LoadedElsewhere implements domain.TransportItemRepository.
func (r *ItemRepo) LoadedElsewhere(ctx context.Context, order *domain.TransportOrder) (map[uuid.UUID]int, error) {
	loaded := map[uuid.UUID]int{}
	if order.ProjectID == nil || (order.Type != domain.OrderTypeDelivery && order.Type != domain.OrderTypePickup) {
		return loaded, nil
	}
	key := order.TenantID.String() + "/" + order.ProjectID.String() + "/" + order.Type
	if _, err := conn(ctx, r.pool).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
		return nil, fmt.Errorf("item_repo: loaded_elsewhere: lock: %w", err)
	}
	rows, err := conn(ctx, r.pool).Query(ctx, `
		SELECT i.equipment_id, SUM(COALESCE(i.quantity, 1))::int
		FROM transport_items i JOIN transport_orders o ON o.id = i.order_id AND o.tenant_id = i.tenant_id
		WHERE o.tenant_id = $1 AND o.project_id = $2 AND o.type = $3 AND o.id <> $4 AND o.status <> $5
		GROUP BY i.equipment_id`, order.TenantID, *order.ProjectID, order.Type, order.ID, domain.StatusCancelled)
	if err != nil {
		return nil, fmt.Errorf("item_repo: loaded_elsewhere: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var equipmentID uuid.UUID
		var quantity int
		if err := rows.Scan(&equipmentID, &quantity); err != nil {
			return nil, fmt.Errorf("item_repo: loaded_elsewhere: %w", err)
		}
		loaded[equipmentID] = quantity
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("item_repo: loaded_elsewhere: %w", err)
	}
	return loaded, nil
}

// Ensure interface compliance at compile time.
var _ domain.TransportItemRepository = (*ItemRepo)(nil)
