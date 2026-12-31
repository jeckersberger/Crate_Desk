package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ownOrTypeCategory joins the equipment's own category and that of its type; the
// own one decides, as it does for the preparation time.
const ownOrTypeCategory = ` LEFT JOIN categories own ON own.tenant_id=e.tenant_id AND own.id=e.category_id
	LEFT JOIN equipment_types t ON t.tenant_id=e.tenant_id AND t.id=e.equipment_type_id
	LEFT JOIN categories inherited ON inherited.tenant_id=e.tenant_id AND inherited.id=t.category_id `

// recordCleaning notes returned material that has to be cleaned first. Damaged
// material goes to the workshop instead.
func recordCleaning(ctx context.Context, tx pgx.Tx, tenant, operation uuid.UUID, a rental.Allocation, quantity int, damaged bool, at time.Time) error {
	if damaged || quantity <= 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO equipment_cleaning(tenant_id,id,equipment_id,project_id,quantity,returned_at)
		SELECT e.tenant_id,$3,e.id,$4,$5,$6 FROM equipment e`+ownOrTypeCategory+`WHERE e.tenant_id=$1 AND e.id=$2 AND COALESCE(own.clean_after_return,inherited.clean_after_return,FALSE)
		ON CONFLICT (tenant_id,id) DO UPDATE SET quantity=equipment_cleaning.quantity+EXCLUDED.quantity`, tenant, a.EquipmentID, operation, a.ProjectID, quantity, at)
	return err
}

// checkCleaned refuses to hand out more than the clean part of the stock.
func checkCleaned(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID, available, wanted int64) error {
	var waiting int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(quantity-cleaned),0) FROM equipment_cleaning WHERE tenant_id=$1 AND equipment_id=$2 AND cleaned<quantity`, tenant, equipment).Scan(&waiting); err != nil {
		return err
	}
	if waiting = min(waiting, available); waiting > 0 && available >= wanted && available-waiting < wanted {
		return conflict(fmt.Sprintf("%d Stück warten noch auf die Reinigung. Bitte unter „Lager → Reinigung“ zuerst als gereinigt melden.", waiting))
	}
	return nil
}

const cleaningColumns = `c.id,c.equipment_id,e.name,COALESCE(e.barcode,''),e.unit,c.project_id,c.quantity,c.cleaned,c.returned_at FROM equipment_cleaning c JOIN equipment e ON e.tenant_id=c.tenant_id AND e.id=c.equipment_id`

func scanCleaning(row pgx.CollectableRow) (c domain.Cleaning, err error) {
	err = row.Scan(&c.ID, &c.EquipmentID, &c.EquipmentName, &c.Barcode, &c.Unit, &c.ProjectID, &c.Quantity, &c.Cleaned, &c.ReturnedAt)
	return
}

// OpenCleaning lists what waits to be cleaned, oldest return first.
func (r *RentalRepo) OpenCleaning(ctx context.Context, tenant uuid.UUID, equipment *uuid.UUID) ([]domain.Cleaning, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+cleaningColumns+` WHERE c.tenant_id=$1 AND c.cleaned<c.quantity AND ($2::uuid IS NULL OR c.equipment_id=$2) ORDER BY c.returned_at,c.id LIMIT 1000`, tenant, equipment)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanCleaning)
}

// SetCleaned stores how much of a return is clean by now. The total instead of a
// difference makes a repeated request harmless.
func (r *RentalRepo) SetCleaned(ctx context.Context, tenant, actor, id uuid.UUID, cleaned int) (*domain.Cleaning, error) {
	var result domain.Cleaning
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var equipment uuid.UUID
		var quantity, before int
		err := tx.QueryRow(ctx, `SELECT equipment_id,quantity,cleaned FROM equipment_cleaning WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&equipment, &quantity, &before)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return err
		}
		if cleaned < 0 || cleaned > quantity {
			return badCommand(fmt.Sprintf("Bitte eine Menge von 0 bis %d angeben.", quantity))
		}
		if cleaned != before {
			if _, err = tx.Exec(ctx, `UPDATE equipment_cleaning SET cleaned=$3,updated_by=$4,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, id, cleaned, actor); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,'cleaning.updated',$4,jsonb_build_object('cleaning_id',$5::uuid,'before',$6::int,'after',$7::int,'quantity',$8::int))`, uuid.New(), tenant, equipment, actor, id, before, cleaned, quantity); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT `+cleaningColumns+` WHERE c.tenant_id=$1 AND c.id=$2`, tenant, id)
		if err != nil {
			return err
		}
		result, err = pgx.CollectExactlyOneRow(rows, scanCleaning)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
