package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"strings"
)

func ValidateTransferCreate(c rental.TransferCreate) error {
	if c.OperationID == uuid.Nil || len(c.Items) < 1 || len(c.Items) > rental.TransferMaxLines || len(c.Notes) > 2000 {
		return badCommand("Bitte 1 bis 200 Positionen angeben; die Notiz darf höchstens 2000 Zeichen lang sein.")
	}
	seen := map[rental.TransferPlanLine]bool{}
	for _, l := range c.Items {
		if l.EquipmentID == uuid.Nil || l.FromLocationID == uuid.Nil || l.ToLocationID == uuid.Nil || l.FromLocationID == l.ToLocationID || (l.StockClass != "available" && l.StockClass != "blocked") || l.Quantity < 1 || l.Quantity > 2147483647 || seen[l] {
			return badCommand("Eine Position ist ungültig oder doppelt. Bitte verschiedene Lagerplätze und eine Menge größer als 0 angeben.")
		}
		seen[l] = true
	}
	return nil
}
func ValidateTransferCommand(c rental.TransferCommand) error {
	if c.OperationID == uuid.Nil || c.ExpectedRevision == nil || *c.ExpectedRevision < 1 || *c.ExpectedRevision == 9223372036854775807 || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 2000 {
		return badCommand("Bitte einen Grund angeben.")
	}
	switch c.Action {
	case "cancel":
		if len(c.Items) > 0 || len(c.ExpectedStockRevisions) > 0 {
			return badCommand("Beim Abbrechen einer Umlagerung können keine Positionen angegeben werden.")
		}
	case "dispatch":
		if len(c.Items) > 0 || len(c.ExpectedStockRevisions) == 0 {
			return badCommand("Die Angaben zum Versand sind unvollständig. Bitte neu laden.")
		}
	case "receive", "return_to_source", "resolve_loss":
		if len(c.Items) == 0 || len(c.Items) > rental.TransferMaxLines || len(c.ExpectedStockRevisions) == 0 {
			return badCommand("Bitte mindestens eine Position mit Menge angeben.")
		}
	default:
		return badCommand("Diese Aktion ist für Umlagerungen nicht möglich.")
	}
	if len(c.ExpectedStockRevisions) > rental.TransferMaxLines {
		return badCommand("Es wurden zu viele Geräte übermittelt. Bitte neu laden.")
	}
	ids := map[uuid.UUID]bool{}
	for _, e := range c.ExpectedStockRevisions {
		if e.EquipmentID == uuid.Nil || ids[e.EquipmentID] || e.ExpectedRevision < 0 || e.ExpectedRevision == 9223372036854775807 {
			return badCommand("Die Bestandsdaten eines Geräts sind ungültig oder doppelt. Bitte neu laden.")
		}
		ids[e.EquipmentID] = true
	}
	ids = map[uuid.UUID]bool{}
	for _, l := range c.Items {
		if l.LineID == uuid.Nil || ids[l.LineID] {
			return badCommand("Eine Position ist ungültig oder doppelt. Bitte neu laden.")
		}
		ids[l.LineID] = true
		if c.Action == "resolve_loss" {
			if l.Quantity == nil || *l.Quantity < 1 || *l.Quantity > 2147483647 || l.QuantityAvailable != nil || l.QuantityBlocked != nil {
				return badCommand("Bitte für den Verlust eine Menge größer als 0 angeben.")
			}
		} else {
			if l.Quantity != nil || l.QuantityAvailable == nil || l.QuantityBlocked == nil || *l.QuantityAvailable < 0 || *l.QuantityBlocked < 0 || *l.QuantityAvailable > 2147483647 || *l.QuantityBlocked > 2147483647 || *l.QuantityAvailable+*l.QuantityBlocked < 1 || *l.QuantityAvailable+*l.QuantityBlocked > 2147483647 {
				return badCommand("Bitte verfügbare und gesperrte Menge angeben; zusammen müssen sie größer als 0 sein.")
			}
		}
	}
	return nil
}
func replayTransfer(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID, hash string) (*rental.TransferResult, error) {
	if err := lockOtherOperation(ctx, tx, tenant, op); err != nil {
		return nil, err
	}
	var saved string
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT command_hash,result FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&saved, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if saved != hash {
		return nil, conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
	}
	var result rental.TransferResult
	err = json.Unmarshal(raw, &result)
	return &result, err
}
func saveTransferLine(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, l rental.TransferLine) error {
	raw, _ := json.Marshal(l)
	_, err := tx.Exec(ctx, `INSERT INTO stock_transfer_lines(tenant_id,transfer_id,id,equipment_id,quantity_in_transit,line) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(tenant_id,transfer_id,id) DO UPDATE SET quantity_in_transit=EXCLUDED.quantity_in_transit,line=EXCLUDED.line`, tenant, id, l.ID, l.EquipmentID, l.QuantityInTransit, raw)
	return err
}
func saveTransferReceipt(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, hash string, result *rental.TransferResult, command any) error {
	header, _ := json.Marshal(result.Transfer)
	raw, _ := json.Marshal(result)
	body, _ := json.Marshal(command)
	if _, err := tx.Exec(ctx, `UPDATE stock_transfers SET header=$3,last_receipt=$4 WHERE tenant_id=$1 AND id=$2`, tenant, result.TransferID, header, raw); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, result.OperationID, hash, raw); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO stock_transfer_audit(tenant_id,transfer_id,operation_id,actor_id,action,command,result) VALUES($1,$2,$3,$4,$5,$6,$7)`, tenant, result.TransferID, result.OperationID, result.ActorID, result.Action, body, raw); err != nil {
		return err
	}
	if len(result.Changes) > 0 {
		_, err := tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,$4,$5)`, uuid.New(), tenant, result.OperationID, "stock."+transferStockAction(result.Action), raw)
		return err
	}
	return nil
}
func transferStockAction(action string) string {
	return map[string]string{"dispatch": "transfer_dispatched", "receive": "transfer_received", "return_to_source": "transfer_returned", "resolve_loss": "transfer_loss"}[action]
}
