package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"time"
)

func (r *RentalRepo) ResolveWarehouse(ctx context.Context, tenant, actor, equipment, op uuid.UUID, request rental.WarehouseResolve) (result *rental.WarehouseResolution, err error) {
	c := request.Command
	hash, err := warehouseIdentity(tenant, actor, equipment, c)
	if err != nil {
		return nil, err
	}
	if op != c.OperationID {
		return nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if e := warehouseLock(ctx, tx, tenant, op); e != nil {
			return e
		}
		if e := warehouseClaim(ctx, tx, tenant, op, hash); e != nil {
			return e
		}
		var raw []byte
		e := tx.QueryRow(ctx, `SELECT result FROM warehouse_resolutions WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&raw)
		if e == nil {
			result = &rental.WarehouseResolution{}
			return json.Unmarshal(raw, result)
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		receipt, e := warehouseSaved(ctx, tx, tenant, op)
		if e != nil {
			return e
		}
		result = &rental.WarehouseResolution{OperationID: op, TenantID: tenant, EquipmentID: equipment, ActorID: actor, Action: c.Action, Outcome: "cancelled", ResolvedAt: time.Now().UTC(), Command: c, Receipt: receipt}
		if receipt != nil {
			result.Outcome = "accepted"
		}
		raw, e = json.Marshal(result)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO warehouse_resolutions(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, op, hash, raw)
		return e
	})
	return
}
func (r *RentalRepo) WarehouseHistory(ctx context.Context, tenant, equipment uuid.UUID, page, perPage int) (result []rental.WarehouseReceipt, total int64, err error) {
	result = []rental.WarehouseReceipt{}
	if tenant == uuid.Nil {
		err = apperrors.ErrUnauthorized
		return
	}
	if equipment == uuid.Nil || page < 1 || page > 1000000 || perPage < 1 || perPage > 100 {
		err = badCommand("Das Gerät oder die Seitenangabe ist ungültig. Bitte neu laden.")
		return
	}
	var exists bool
	err = r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2)`, tenant, equipment).Scan(&exists)
	if err != nil {
		return
	}
	if !exists {
		err = apperrors.ErrNotFound
		return
	}
	err = r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM warehouse_receipts WHERE tenant_id=$1 AND equipment_id=$2`, tenant, equipment).Scan(&total)
	if err != nil {
		return
	}
	rows, e := r.pool.Query(ctx, `SELECT result FROM warehouse_receipts WHERE tenant_id=$1 AND equipment_id=$2 ORDER BY accepted_at DESC,operation_id LIMIT $3 OFFSET $4`, tenant, equipment, perPage, (page-1)*perPage)
	if e != nil {
		err = e
		return
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var receipt rental.WarehouseReceipt
		if err = rows.Scan(&raw); err != nil {
			return
		}
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return
		}
		result = append(result, receipt)
	}
	err = rows.Err()
	return
}
