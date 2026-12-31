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
	"sort"
	"time"
)

func transferHeader(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (rental.TransferHeader, *rental.TransferResult, error) {
	var h rental.TransferHeader
	var last *rental.TransferResult
	var raw, receipt []byte
	err := tx.QueryRow(ctx, `SELECT header,last_receipt FROM stock_transfers WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&raw, &receipt)
	if errors.Is(err, pgx.ErrNoRows) {
		return h, nil, apperrors.ErrNotFound
	}
	if err != nil {
		return h, nil, err
	}
	if err = json.Unmarshal(raw, &h); err != nil {
		return h, nil, err
	}
	if len(receipt) > 0 {
		err = json.Unmarshal(receipt, &last)
	}
	return h, last, err
}
func transferLines(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) ([]rental.TransferLine, error) {
	rows, err := tx.Query(ctx, `SELECT line FROM stock_transfer_lines WHERE tenant_id=$1 AND transfer_id=$2 ORDER BY id`, tenant, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []rental.TransferLine{}
	for rows.Next() {
		var raw []byte
		var l rental.TransferLine
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &l); err != nil {
			return nil, err
		}
		result = append(result, l)
	}
	return result, rows.Err()
}
func transferEquipmentIDs(lines []rental.TransferLine) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	ids := []uuid.UUID{}
	for _, l := range lines {
		if !seen[l.EquipmentID] {
			seen[l.EquipmentID] = true
			ids = append(ids, l.EquipmentID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids
}
func (r *RentalRepo) TransferDetail(ctx context.Context, tenant, id uuid.UUID) (*rental.TransferDetail, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	result := rental.TransferDetail{Equipment: []rental.TransferEquipment{}}
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		result.Transfer, result.LastReceipt, err = transferHeader(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		result.Lines, err = transferLines(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		for _, e := range transferEquipmentIDs(result.Lines) {
			stock, err := stockLocked(ctx, tx, tenant, e, time.Now().UTC())
			if err != nil {
				return err
			}
			result.Equipment = append(result.Equipment, rental.TransferEquipment{EquipmentID: e, Stock: stock})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
func validTransferPage(page, perPage int) bool {
	return page >= 1 && page <= 1000000 && perPage >= 1 && perPage <= 100
}
func (r *RentalRepo) ListTransfers(ctx context.Context, tenant uuid.UUID, page, perPage int) ([]rental.TransferHeader, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	if !validTransferPage(page, perPage) {
		return nil, 0, badCommand("Die Seitenangabe ist ungültig. Bitte neu laden.")
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM stock_transfers WHERE tenant_id=$1`, tenant).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT header FROM stock_transfers WHERE tenant_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`, tenant, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []rental.TransferHeader{}
	for rows.Next() {
		var raw []byte
		var h rental.TransferHeader
		if err = rows.Scan(&raw); err != nil {
			return nil, 0, err
		}
		if err = json.Unmarshal(raw, &h); err != nil {
			return nil, 0, err
		}
		result = append(result, h)
	}
	return result, total, rows.Err()
}
func (r *RentalRepo) TransferHistory(ctx context.Context, tenant, id uuid.UUID, page, perPage int) ([]rental.TransferResult, int64, error) {
	if tenant == uuid.Nil {
		return nil, 0, apperrors.ErrUnauthorized
	}
	if !validTransferPage(page, perPage) {
		return nil, 0, badCommand("Die Seitenangabe ist ungültig. Bitte neu laden.")
	}
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM stock_transfers WHERE tenant_id=$1 AND id=$2)`, tenant, id).Scan(&exists); err != nil {
		return nil, 0, err
	}
	if !exists {
		return nil, 0, apperrors.ErrNotFound
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM stock_transfer_audit WHERE tenant_id=$1 AND transfer_id=$2`, tenant, id).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, `SELECT result FROM stock_transfer_audit WHERE tenant_id=$1 AND transfer_id=$2 ORDER BY (result->'transfer'->>'revision')::bigint DESC LIMIT $3 OFFSET $4`, tenant, id, perPage, (page-1)*perPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []rental.TransferResult{}
	for rows.Next() {
		var raw []byte
		var receipt rental.TransferResult
		if err = rows.Scan(&raw); err != nil {
			return nil, 0, err
		}
		if err = json.Unmarshal(raw, &receipt); err != nil {
			return nil, 0, err
		}
		result = append(result, receipt)
	}
	return result, total, rows.Err()
}
