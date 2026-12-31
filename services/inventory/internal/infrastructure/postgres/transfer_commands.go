package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"time"
)

func (r *RentalRepo) CreateTransfer(ctx context.Context, tenant, actor uuid.UUID, c rental.TransferCreate, verify RentalVerifier) (*rental.TransferResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if err := ValidateTransferCreate(c); err != nil {
		return nil, err
	}
	id := uuid.NewSHA1(tenant, []byte("stock-transfer:"+c.OperationID.String()))
	hash := countHash(actor, id, "transfer.create", c)
	var result *rental.TransferResult
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		result, err = replayTransfer(ctx, tx, tenant, c.OperationID, hash)
		if err != nil || result != nil {
			return err
		}
		now := time.Now().UTC()
		lines := []rental.TransferLine{}
		for i, plan := range c.Items {
			lines = append(lines, rental.TransferLine{ID: uuid.NewSHA1(id, []byte(fmt.Sprintf("line:%d", i))), TransferPlanLine: plan})
		}
		labels := map[uuid.UUID][2]string{}
		for _, equipment := range transferEquipmentIDs(lines) {
			if _, err = stockLocked(ctx, tx, tenant, equipment, now); err != nil {
				return err
			}
			var name, barcode string
			if err = tx.QueryRow(ctx, `SELECT name,COALESCE(barcode,'') FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, equipment).Scan(&name, &barcode); err != nil {
				return err
			}
			labels[equipment] = [2]string{name, barcode}
		}
		for i := range lines {
			l := &lines[i]
			if err = verifyLocation(ctx, verify, &l.FromLocationID, true); err != nil {
				return err
			}
			if err = verifyLocation(ctx, verify, &l.ToLocationID, false); err != nil {
				return err
			}
			l.EquipmentName = labels[l.EquipmentID][0]
			l.Barcode = labels[l.EquipmentID][1]
		}
		header := rental.TransferHeader{ID: id, TenantID: tenant, Status: "planned", Revision: 1, LineCount: len(lines), CreatedBy: actor, CreatedAt: now, Notes: c.Notes}
		raw, _ := json.Marshal(header)
		if _, err = tx.Exec(ctx, `INSERT INTO stock_transfers(tenant_id,id,header) VALUES($1,$2,$3)`, tenant, id, raw); err != nil {
			return err
		}
		for _, line := range lines {
			if err = saveTransferLine(ctx, tx, tenant, id, line); err != nil {
				return err
			}
		}
		// All APIs and frozen receipts use the same stable line order.
		lines, err = transferLines(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		result = &rental.TransferResult{OperationID: c.OperationID, Action: "create", TransferID: id, ActorID: actor, AcceptedAt: now, Transfer: header, Lines: lines, Changes: []rental.CountStockChange{}}
		return saveTransferReceipt(ctx, tx, tenant, hash, result, c)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (r *RentalRepo) ExecuteTransfer(ctx context.Context, tenant, actor, id uuid.UUID, c rental.TransferCommand, verify RentalVerifier) (*rental.TransferResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if id == uuid.Nil {
		return nil, badCommand("Bitte eine Umlagerung auswählen.")
	}
	if err := ValidateTransferCommand(c); err != nil {
		return nil, err
	}
	hash := countHash(actor, id, "transfer."+c.Action, c)
	var result *rental.TransferResult
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		result, err = replayTransfer(ctx, tx, tenant, c.OperationID, hash)
		if err != nil || result != nil {
			return err
		}
		header, _, err := transferHeader(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		if header.Revision != *c.ExpectedRevision {
			return conflict("Die Umlagerung wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		lines, err := transferLines(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		if len(lines) != header.LineCount {
			return conflict("Die Umlagerung ist unvollständig. Bitte neu laden.")
		}
		now := time.Now().UTC()
		result = &rental.TransferResult{OperationID: c.OperationID, Action: c.Action, TransferID: id, ActorID: actor, AcceptedAt: now, Reason: c.Reason, Transfer: header, Lines: lines, Changes: []rental.CountStockChange{}}
		switch c.Action {
		case "cancel":
			if header.Status != "planned" {
				return conflict("Die Umlagerung ist bereits unterwegs oder beendet. Bitte Wareneingang, Rückgabe oder Verlust buchen.")
			}
			result.Transfer.Status = "cancelled"
			result.Transfer.CompletedBy = &actor
			result.Transfer.CompletedAt = &now
		case "dispatch":
			if header.Status != "planned" {
				return conflict("Nur geplante Umlagerungen können versendet werden. Bitte neu laden.")
			}
			if err = applyTransferStock(ctx, tx, tenant, result, c, verify); err != nil {
				return err
			}
			result.Transfer.Status = "in_transit"
			result.Transfer.DispatchedBy = &actor
			result.Transfer.DispatchedAt = &now
		default:
			if header.Status != "in_transit" {
				return conflict("Bei dieser Umlagerung ist nichts mehr unterwegs. Bitte neu laden.")
			}
			if err = applyTransferStock(ctx, tx, tenant, result, c, verify); err != nil {
				return err
			}
			remaining := int64(0)
			for _, line := range result.Lines {
				remaining += line.QuantityInTransit
			}
			if remaining == 0 {
				result.Transfer.Status = "completed"
				result.Transfer.CompletedBy = &actor
				result.Transfer.CompletedAt = &now
			}
		}
		result.Transfer.Revision++
		return saveTransferReceipt(ctx, tx, tenant, hash, result, c)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
