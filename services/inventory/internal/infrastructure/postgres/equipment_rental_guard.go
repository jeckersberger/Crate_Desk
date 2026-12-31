package postgres

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// Every generic mutation locks the same equipment row as the rental core.
func (r *EquipmentRepo) guarded(ctx context.Context, id, tenant uuid.UUID, fn func(*EquipmentRepo, *domain.Equipment, int) error) error {
	pool, ok := r.pool.(*pgxpool.Pool)
	if !ok {
		return apperrors.ErrInternal
	}
	return database.WithTx(ctx, pool, func(tx pgx.Tx) error {
		current, err := scanEquipment(tx.QueryRow(ctx, `SELECT `+equipmentColumns+` FROM equipment WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenant))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return err
		}
		if current.Loan != nil {
			return loanedMasterdata(current.Loan.Partner)
		}
		var blocked int
		if err := tx.QueryRow(ctx, `SELECT quantity_blocked FROM equipment WHERE id=$1 AND tenant_id=$2`, id, tenant).Scan(&blocked); err != nil {
			return err
		}
		return fn(&EquipmentRepo{pool: tx}, current, blocked)
	})
}

func (r *EquipmentRepo) Update(ctx context.Context, e *domain.Equipment) error {
	return r.guarded(ctx, e.ID, e.TenantID, func(locked *EquipmentRepo, current *domain.Equipment, blocked int) error {
		if !e.UpdatedAt.Equal(current.UpdatedAt) {
			return conflict("Das Gerät wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if e.QuantityTotal != current.QuantityTotal {
			return conflict("Bestandsmengen über Bestand abgleichen ändern")
		}
		e.QuantityAvailable = current.QuantityAvailable
		e.QuantityBlocked = blocked
		e.QuantityInTransit = current.QuantityInTransit
		e.Status = current.Status
		e.Condition = current.Condition
		e.LocationID = current.LocationID
		e.IsActive = current.IsActive
		e.RFIDTag = current.RFIDTag
		return locked.update(ctx, e)
	})
}

func rentalMutationAllowed(ctx context.Context, db database.DBTX, id, tenant uuid.UUID, blocked int) error {
	var transit int
	if err := db.QueryRow(ctx, `SELECT quantity_in_transit FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&transit); err != nil {
		return err
	}
	if transit > 0 {
		return conflict("Das Gerät ist noch in einer Umlagerung unterwegs. Bitte die Umlagerung zuerst abschließen.")
	}
	var committed bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND status<>'released' AND quantity>returned+returned_damaged)`, tenant, id).Scan(&committed); err != nil {
		return err
	}
	if committed || blocked > 0 {
		return conflict("Das Gerät ist noch reserviert, ausgegeben oder gesperrt. Bitte zuerst Reservierungen, Rückgaben und Sperren klären.")
	}
	return nil
}
func (r *EquipmentRepo) UpdateStatus(ctx context.Context, id, tenant uuid.UUID, status string) error {
	return r.guarded(ctx, id, tenant, func(locked *EquipmentRepo, current *domain.Equipment, blocked int) error {
		if current.Status == status {
			return nil
		}
		return conflict("Betriebsstatus über Bestand abgleichen ändern")
	})
}
func (r *EquipmentRepo) UpdateCondition(ctx context.Context, id, tenant uuid.UUID, condition string) error {
	return r.guarded(ctx, id, tenant, func(locked *EquipmentRepo, current *domain.Equipment, blocked int) error {
		if current.Condition == condition {
			return nil
		}
		return conflict("Gerätezustand über Bestand abgleichen oder Reparaturfreigabe ändern")
	})
}
func (r *EquipmentRepo) Deactivate(ctx context.Context, id, tenant uuid.UUID) error {
	return r.guarded(ctx, id, tenant, func(locked *EquipmentRepo, current *domain.Equipment, blocked int) error {
		if err := rentalMutationAllowed(ctx, locked.pool, id, tenant, blocked); err != nil {
			return err
		}
		return locked.deactivate(ctx, id, tenant)
	})
}
