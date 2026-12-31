package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const accessorySelect = `SELECT a.equipment_id,e.id,e.name,COALESCE(e.sku,''),e.kind,e.unit,COALESCE(e.is_active,FALSE),a.quantity,a.required
	FROM equipment_accessories a JOIN equipment e ON e.tenant_id=a.tenant_id AND e.id=a.accessory_id`

func accessoryLinks(ctx context.Context, db database.DBTX, query string, args ...any) ([]domain.AccessoryLink, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("accessory_repo: %w", err)
	}
	links, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l domain.AccessoryLink, err error) {
		err = row.Scan(&l.Owner, &l.EquipmentID, &l.Name, &l.SKU, &l.Kind, &l.Unit, &l.IsActive, &l.Quantity, &l.Required)
		return
	})
	if err != nil {
		return nil, fmt.Errorf("accessory_repo: %w", err)
	}
	return links, nil
}

func (r *RentalRepo) requireEquipment(ctx context.Context, db database.DBTX, tenant uuid.UUID, ids ...uuid.UUID) error {
	if tenant == uuid.Nil {
		return apperrors.ErrUnauthorized
	}
	var found int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM equipment WHERE tenant_id=$1 AND id=ANY($2)`, tenant, ids).Scan(&found); err != nil {
		return fmt.Errorf("accessory_repo: %w", err)
	}
	if found != len(ids) {
		return apperrors.ErrNotFound
	}
	return nil
}

// Accessories lists what was entered directly at one item.
func (r *RentalRepo) Accessories(ctx context.Context, tenant, equipment uuid.UUID) ([]domain.Accessory, error) {
	if err := r.requireEquipment(ctx, r.pool, tenant, equipment); err != nil {
		return nil, err
	}
	links, err := accessoryLinks(ctx, r.pool, accessorySelect+` WHERE a.tenant_id=$1 AND a.equipment_id=$2 ORDER BY a.required DESC,e.name,e.id`, tenant, equipment)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Accessory, len(links))
	for i, link := range links {
		result[i] = link.Accessory
	}
	return result, nil
}

// OfferedAccessories adds up what goes along with one piece, over all levels.
func (r *RentalRepo) OfferedAccessories(ctx context.Context, tenant, equipment uuid.UUID) ([]domain.Accessory, error) {
	if err := r.requireEquipment(ctx, r.pool, tenant, equipment); err != nil {
		return nil, err
	}
	links, err := accessoryLinks(ctx, r.pool, `WITH RECURSIVE reachable(id) AS (
			SELECT $2::uuid UNION SELECT a.accessory_id FROM equipment_accessories a JOIN reachable ON a.equipment_id=reachable.id WHERE a.tenant_id=$1
		) `+accessorySelect+` WHERE a.tenant_id=$1 AND a.equipment_id IN (SELECT id FROM reachable)`, tenant, equipment)
	if err != nil {
		return nil, err
	}
	return domain.OfferAccessories(equipment, links), nil
}

// lockAccessories lets one change per tenant check and write the links, so two
// changes at once cannot close a cycle.
func lockAccessories(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "accessories:"+tenant.String())
	return err
}

// SetAccessory adds an accessory or changes its quantity and binding.
func (r *RentalRepo) SetAccessory(ctx context.Context, tenant, actor, equipment, accessory uuid.UUID, wanted domain.AccessoryRequest) error {
	if wanted.Quantity < 1 || wanted.Quantity > domain.MaxAccessoryQuantity {
		return badCommand("Die Menge muss eine ganze Zahl zwischen 1 und 1000 sein.")
	}
	if equipment == accessory {
		return badCommand("Ein Gerät kann nicht sein eigenes Zubehör sein.")
	}
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockAccessories(ctx, tx, tenant); err != nil {
			return err
		}
		if err := r.requireEquipment(ctx, tx, tenant, equipment, accessory); err != nil {
			return err
		}
		if err := requireOwn(ctx, tx, tenant, equipment, accessory); err != nil {
			return err
		}
		var cycle bool
		if err := tx.QueryRow(ctx, `WITH RECURSIVE reachable(id) AS (
				SELECT $2::uuid UNION SELECT a.accessory_id FROM equipment_accessories a JOIN reachable ON a.equipment_id=reachable.id WHERE a.tenant_id=$1
			) SELECT EXISTS(SELECT 1 FROM reachable WHERE id=$3)`, tenant, accessory, equipment).Scan(&cycle); err != nil {
			return err
		}
		if cycle {
			return conflict("Das geht nicht: Dieses Gerät ist selbst schon Zubehör des gewählten Artikels, direkt oder über weiteres Zubehör.")
		}
		var others int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM equipment_accessories WHERE tenant_id=$1 AND equipment_id=$2 AND accessory_id<>$3`, tenant, equipment, accessory).Scan(&others); err != nil {
			return err
		}
		if others >= domain.MaxAccessories {
			return conflict("Es sind höchstens 50 Zubehörteile je Gerät möglich.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO equipment_accessories(tenant_id,equipment_id,accessory_id,quantity,required) VALUES($1,$2,$3,$4,$5)
			ON CONFLICT(tenant_id,equipment_id,accessory_id) DO UPDATE SET quantity=EXCLUDED.quantity,required=EXCLUDED.required`,
			tenant, equipment, accessory, wanted.Quantity, wanted.Required); err != nil {
			return err
		}
		return equipmentAudit(ctx, tx, tenant, actor, equipment, "accessory.set", map[string]any{"accessory_id": accessory, "quantity": wanted.Quantity, "required": wanted.Required})
	})
}

// RemoveAccessory ends the link; both items stay as they are.
func (r *RentalRepo) RemoveAccessory(ctx context.Context, tenant, actor, equipment, accessory uuid.UUID) error {
	if tenant == uuid.Nil {
		return apperrors.ErrUnauthorized
	}
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var quantity int
		err := tx.QueryRow(ctx, `DELETE FROM equipment_accessories WHERE tenant_id=$1 AND equipment_id=$2 AND accessory_id=$3 RETURNING quantity`, tenant, equipment, accessory).Scan(&quantity)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return err
		}
		return equipmentAudit(ctx, tx, tenant, actor, equipment, "accessory.removed", map[string]any{"accessory_id": accessory, "quantity": quantity})
	})
}
