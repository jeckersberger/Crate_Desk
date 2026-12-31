package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// LoadBasis lädt alles für die Preisberechnung in einem Zug. Die Anzahl der
// Abfragen hängt nicht von der Anzahl der Positionen ab.
func (repo *PriceRuleRepo) LoadBasis(ctx context.Context, tenantID uuid.UUID, equipmentIDs []uuid.UUID, bundleIDs []uuid.UUID) (*domain.PriceBasis, error) {
	basis := &domain.PriceBasis{
		Equipment: map[uuid.UUID]domain.PricedItem{}, Bundles: map[uuid.UUID]domain.PricedBundle{},
		DeviceRules: map[uuid.UUID]*domain.PriceRule{}, CategoryRules: map[uuid.UUID]*domain.PriceRule{},
		Categories: map[uuid.UUID]domain.PricedCategory{},
	}
	var err error
	if basis.Factors, err = repo.Factors(ctx, tenantID); err != nil {
		return nil, err
	}

	rules, err := queryPriceRules(ctx, repo.pool, priceRuleSelect+`
		WHERE r.tenant_id = $1 AND COALESCE(r.is_active, TRUE) AND (r.equipment_id = ANY($2) OR (r.equipment_id IS NULL AND r.category_id IS NOT NULL))
		ORDER BY r.created_at, r.id`, tenantID, uuidList(equipmentIDs))
	if err != nil {
		return nil, fmt.Errorf("price_basis_repo: rules: %w", err)
	}
	for _, rule := range rules {
		// Aus alten Ständen kann es doppelte Regeln geben; dann gilt die älteste.
		target, id := basis.CategoryRules, rule.CategoryID
		if rule.EquipmentID != nil {
			target, id = basis.DeviceRules, rule.EquipmentID
		}
		if target[*id] == nil {
			target[*id] = rule
		}
	}

	err = repo.each(ctx, func(row pgx.CollectableRow) error {
		var id uuid.UUID
		var category domain.PricedCategory
		if err := row.Scan(&id, &category.Name, &category.ParentID); err != nil {
			return err
		}
		basis.Categories[id] = category
		return nil
	}, `SELECT id, name, parent_id FROM categories WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("price_basis_repo: categories: %w", err)
	}

	err = repo.each(ctx, func(row pgx.CollectableRow) error {
		var id uuid.UUID
		var item domain.PricedItem
		if err := row.Scan(&id, &item.Name, &item.CategoryID, &item.DayPrice, &item.WeekPrice, &item.Unit, &item.Consumable); err != nil {
			return err
		}
		basis.Equipment[id] = item
		return nil
	}, `SELECT id, name, category_id, GREATEST(COALESCE(rental_price_day, 0), 0), GREATEST(COALESCE(rental_price_week, 0), 0), unit, kind = 'consumable'
		FROM equipment WHERE tenant_id = $1 AND id = ANY($2)`, tenantID, uuidList(equipmentIDs))
	if err != nil {
		return nil, fmt.Errorf("price_basis_repo: equipment: %w", err)
	}
	if len(bundleIDs) == 0 {
		return basis, nil
	}

	err = repo.each(ctx, func(row pgx.CollectableRow) error {
		var id uuid.UUID
		var name string
		var part domain.BundlePart
		if err := row.Scan(&id, &name, &part.Quantity, &part.Optional, &part.Item.Name, &part.Item.CategoryID, &part.Item.DayPrice, &part.Item.WeekPrice, &part.Item.Consumable); err != nil {
			return err
		}
		bundle := basis.Bundles[id]
		bundle.Name = name
		if part.Quantity > 0 {
			bundle.Parts = append(bundle.Parts, part)
		}
		basis.Bundles[id] = bundle
		return nil
	}, `SELECT b.id, b.name, COALESCE(i.quantity, 0), COALESCE(i.is_optional, FALSE), COALESCE(t.name, 'Unbekannter Gerätetyp'), t.category_id,
			GREATEST(COALESCE(t.default_rental_price_day, 0), 0), GREATEST(COALESCE(t.default_rental_price_week, 0), 0), `+consumedType+`
		FROM equipment_bundles b
		LEFT JOIN equipment_bundle_items i ON i.bundle_id = b.id
		LEFT JOIN equipment_types t ON t.id = i.equipment_type_id AND t.tenant_id = b.tenant_id
		WHERE b.tenant_id = $1 AND b.id = ANY($2)
		ORDER BY b.id, i.sort_order, i.id`, tenantID, uuidList(bundleIDs))
	if err != nil {
		return nil, fmt.Errorf("price_basis_repo: bundles: %w", err)
	}
	return basis, nil
}

// consumedType: Ein Gerätetyp zählt als Verbrauchsmaterial, wenn es alle seine Stücke sind.
const consumedType = `COALESCE((SELECT bool_and(c.kind = 'consumable') FROM equipment c WHERE c.tenant_id = t.tenant_id AND c.equipment_type_id = t.id), FALSE)`

// LoadTypes leaves archived and retired pieces out: they cannot be rented.
func (repo *PriceRuleRepo) LoadTypes(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]domain.PricedType, error) {
	types := map[uuid.UUID]domain.PricedType{}
	err := repo.each(ctx, func(row pgx.CollectableRow) error {
		var id uuid.UUID
		var kind domain.PricedType
		if err := row.Scan(&id, &kind.Item.Name, &kind.Item.CategoryID, &kind.Item.DayPrice, &kind.Item.WeekPrice, &kind.Item.Consumable, &kind.Pieces); err != nil {
			return err
		}
		types[id] = kind
		return nil
	}, `SELECT t.id, t.name, t.category_id, GREATEST(COALESCE(t.default_rental_price_day, 0), 0), GREATEST(COALESCE(t.default_rental_price_week, 0), 0), `+consumedType+`,
			ARRAY(SELECT e.id FROM equipment e WHERE e.tenant_id = t.tenant_id AND e.equipment_type_id = t.id AND `+rentable+` ORDER BY e.id)
		FROM equipment_types t WHERE t.tenant_id = $1 AND t.id = ANY($2)`, tenantID, uuidList(ids))
	if err != nil {
		return nil, fmt.Errorf("price_basis_repo: types: %w", err)
	}
	return types, nil
}

func (repo *PriceRuleRepo) each(ctx context.Context, read func(pgx.CollectableRow) error, query string, args ...any) error {
	rows, err := repo.pool.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	_, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) { return struct{}{}, read(row) })
	return err
}

// uuidList vermeidet NULL statt einer leeren Liste in = ANY(…).
func uuidList(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}
