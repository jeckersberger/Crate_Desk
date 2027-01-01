package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func caseAllocationClaims(ctx context.Context, tx pgx.Tx, tenant, allocation uuid.UUID) (prepared, outstanding int64, err error) {
	err = tx.QueryRow(ctx, `SELECT COALESCE(SUM(prepared),0),COALESCE(SUM(outstanding),0) FROM case_dispatch_lines WHERE tenant_id=$1 AND allocation_id=$2`, tenant, allocation).Scan(&prepared, &outstanding)
	return
}
func casePreparedStock(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID) (q int64, err error) {
	err = tx.QueryRow(ctx, `SELECT COALESCE(SUM(prepared),0) FROM case_dispatch_lines WHERE tenant_id=$1 AND equipment_id=$2 AND prepared>0`, tenant, equipment).Scan(&q)
	return
}
func caseSourcePrepared(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID, source *uuid.UUID) (q int64, err error) {
	err = tx.QueryRow(ctx, `SELECT COALESCE(SUM(prepared),0) FROM case_dispatch_lines WHERE tenant_id=$1 AND equipment_id=$2 AND prepared>0 AND from_location_id IS NOT DISTINCT FROM $3::uuid`, tenant, equipment, source).Scan(&q)
	return
}
func dispatchLocationBalance(s rental.StockSnapshot, id *uuid.UUID) int64 {
	if id == nil {
		return s.UnassignedAvailable
	}
	for _, l := range s.Locations {
		if l.LocationID == *id {
			return l.QuantityAvailable
		}
	}
	return 0
}
