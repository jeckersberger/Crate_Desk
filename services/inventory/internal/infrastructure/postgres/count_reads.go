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
)

func countHeader(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, write bool) (rental.CountHeader, *rental.CountResult, error) {
	var header rental.CountHeader
	var completion *rental.CountResult
	var raw, receipt []byte
	lock := " FOR SHARE"
	if write {
		lock = " FOR UPDATE"
	}
	err := tx.QueryRow(ctx, `SELECT header,completion FROM stock_counts WHERE tenant_id=$1 AND id=$2`+lock, tenant, id).Scan(&raw, &receipt)
	if errors.Is(err, pgx.ErrNoRows) {
		return header, nil, apperrors.ErrNotFound
	}
	if err != nil {
		return header, nil, err
	}
	if err = json.Unmarshal(raw, &header); err != nil {
		return header, nil, err
	}
	if len(receipt) > 0 {
		if err = json.Unmarshal(receipt, &completion); err != nil {
			return header, nil, err
		}
	}
	return header, completion, nil
}
func countLines(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, equipment *uuid.UUID) ([]rental.CountLine, error) {
	rows, err := tx.Query(ctx, `SELECT line FROM stock_count_lines WHERE tenant_id=$1 AND count_id=$2 AND ($3::uuid IS NULL OR equipment_id=$3) ORDER BY equipment_id,location_id NULLS FIRST`, tenant, id, equipment)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []rental.CountLine{}
	for rows.Next() {
		var raw []byte
		var line rental.CountLine
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &line); err != nil {
			return nil, err
		}
		result = append(result, line)
	}
	return result, rows.Err()
}
func countEquipment(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) ([]rental.CountEquipment, error) {
	rows, err := tx.Query(ctx, `SELECT c.baseline,e.stock_revision FROM stock_count_equipment c JOIN equipment e ON e.tenant_id=c.tenant_id AND e.id=c.equipment_id WHERE c.tenant_id=$1 AND c.count_id=$2 ORDER BY c.equipment_id`, tenant, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []rental.CountEquipment{}
	for rows.Next() {
		var raw []byte
		var revision int64
		var equipment rental.CountEquipment
		if err := rows.Scan(&raw, &revision); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &equipment); err != nil {
			return nil, err
		}
		equipment.CurrentStockRevision = revision
		result = append(result, equipment)
	}
	return result, rows.Err()
}
func (r *RentalRepo) CountDetail(ctx context.Context, tenant, id uuid.UUID) (*rental.CountDetail, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	var result rental.CountDetail
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		result.Check, result.Completion, err = countHeader(ctx, tx, tenant, id, false)
		if err != nil {
			return err
		}
		result.Equipment, err = countEquipment(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		result.Lines, err = countLines(ctx, tx, tenant, id, nil)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
func (r *RentalRepo) ListCounts(ctx context.Context, tenant uuid.UUID, page, perPage int) ([]rental.CountHeader, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	if page < 1 || page > 1000000 || perPage < 1 || perPage > 100 {
		return nil, 0, badCommand("Die Seitenangabe ist ungültig. Bitte neu laden.")
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM stock_counts WHERE tenant_id=$1`, tenant).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT header FROM stock_counts WHERE tenant_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`, tenant, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []rental.CountHeader{}
	for rows.Next() {
		var raw []byte
		var header rental.CountHeader
		if err := rows.Scan(&raw); err != nil {
			return nil, 0, err
		}
		if err := json.Unmarshal(raw, &header); err != nil {
			return nil, 0, err
		}
		result = append(result, header)
	}
	return result, total, rows.Err()
}
