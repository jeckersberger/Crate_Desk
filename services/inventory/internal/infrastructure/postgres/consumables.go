package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func isConsumable(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID) (bool, error) {
	var kind string
	err := tx.QueryRow(ctx, `SELECT kind FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, equipment).Scan(&kind)
	return kind == domain.KindConsumable, err
}

func movementReason(action string, consumable bool) string {
	switch {
	case action == rental.Checkout && consumable:
		return "Verbrauch für Projekt"
	case action == rental.Checkout:
		return "Projekt-Ausgabe"
	case consumable:
		return "Rest zurückgelegt"
	default:
		return "Projekt-Rücknahme"
	}
}

// checkUnplannedConsumption keeps material that other projects reserved: what is
// taken without a reservation is gone for good, whenever they need it.
func checkUnplannedConsumption(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, taken rental.Allocation, capacity int) error {
	rows, err := tx.Query(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND id<>$3 AND status<>'released'`, tenant, taken.EquipmentID, taken.ID)
	if err != nil {
		return err
	}
	others, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rental.Allocation, error) { return scanAllocation(row) })
	if err != nil {
		return err
	}
	if stockCommittedPeak(others, time.Now().UTC(), true) > int64(capacity) {
		return conflict("Der übrige Bestand ist für andere Projekte reserviert. Bitte weniger ausgeben oder zuerst nachkaufen.")
	}
	return nil
}

// kindChangeAllowed: a change must not reinterpret material that is on its way.
func kindChangeAllowed(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID) error {
	var busy bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND checked_out>returned+returned_damaged)
		OR EXISTS(SELECT 1 FROM case_dispatch_lines l JOIN case_dispatches d ON d.tenant_id=l.tenant_id AND d.id=l.dispatch_id
			WHERE l.tenant_id=$1 AND l.equipment_id=$2 AND d.status IN ('draft','prepared','checked_out'))`, tenant, equipment).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return conflict("Die Art kann erst geändert werden, wenn nichts mehr ausgegeben oder in einem Case vorbereitet ist.")
	}
	return nil
}
