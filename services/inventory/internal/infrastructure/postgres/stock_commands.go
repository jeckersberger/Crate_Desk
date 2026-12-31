package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"strings"
	"time"
)

func ValidateStockCommand(c rental.StockCommand) error {
	if c.SourceLocationID != nil && (*c.SourceLocationID == uuid.Nil || c.Action != rental.ReleaseRepaired) {
		return badCommand("Ein Quell-Lagerplatz kann nur bei der Reparaturfreigabe angegeben werden.")
	}
	if c.OperationID == uuid.Nil || c.ExpectedRevision == nil || *c.ExpectedRevision < 0 || *c.ExpectedRevision == 9223372036854775807 || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 2000 {
		return badCommand("operation_id, expected_revision und ein Grund (maximal 2000 Zeichen) sind erforderlich")
	}
	for _, q := range []*int{c.Quantity, c.QuantityTotal, c.QuantityAvailable, c.QuantityBlocked} {
		if q != nil && (*q < 0 || int64(*q) > 2147483647) {
			return badCommand("Ungültige Bestandsmenge")
		}
	}
	switch c.Action {
	case rental.ReconcileStock:
		if c.Quantity != nil || c.QuantityTotal == nil || c.QuantityAvailable == nil || c.QuantityBlocked == nil || c.Condition == nil || c.ServiceState == nil {
			return badCommand("Bestandsabgleich benötigt Gesamt-, verfügbare und gesperrte Menge, Zustand und Betriebsstatus")
		}
		if *c.Condition != "operational" && *c.Condition != "good" && *c.Condition != "fair" && *c.Condition != "damaged" && *c.Condition != "decommissioned" {
			return badCommand("Ungültiger Gerätezustand")
		}
		if *c.ServiceState != "ready" && *c.ServiceState != "maintenance" && *c.ServiceState != "retired" {
			return badCommand("Ungültiger Betriebsstatus")
		}
		if (*c.Condition == "damaged" || *c.Condition == "decommissioned") && *c.QuantityAvailable > 0 {
			return badCommand("Beschädigtes oder stillgelegtes Material kann nicht als einsatzfähig gezählt werden")
		}
	case rental.ReleaseRepaired:
		if c.Quantity == nil || *c.Quantity <= 0 || c.QuantityTotal != nil || c.QuantityAvailable != nil || c.QuantityBlocked != nil || c.Condition != nil || c.ServiceState != nil {
			return badCommand("Reparaturfreigabe benötigt ausschließlich eine positive Menge und einen Grund")
		}
	default:
		return badCommand("Ungültiger Bestandsbefehl")
	}
	return nil
}
func (r *RentalRepo) ExecuteStock(ctx context.Context, tenant, actor, equipment uuid.UUID, c rental.StockCommand) (*rental.StockResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if equipment == uuid.Nil {
		return nil, badCommand("equipment_id erforderlich")
	}
	if err := ValidateStockCommand(c); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(struct {
		EquipmentID uuid.UUID           `json:"equipment_id"`
		Command     rental.StockCommand `json:"command"`
	}{equipment, c})
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var result rental.StockResult
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOtherOperation(ctx, tx, tenant, c.OperationID); err != nil {
			return err
		}
		var savedHash string
		var saved []byte
		err := tx.QueryRow(ctx, `SELECT command_hash,result FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, c.OperationID).Scan(&savedHash, &saved)
		if err == nil {
			if savedHash != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			return json.Unmarshal(saved, &result)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if c.Action == rental.ReconcileStock {
			if err := requireOwn(ctx, tx, tenant, equipment); err != nil {
				return err
			}
		}
		now := time.Now().UTC()
		before, err := stockLocked(ctx, tx, tenant, equipment, now)
		if err != nil {
			return err
		}
		if before.StockRevision != *c.ExpectedRevision {
			return conflict("Bestand wurde geändert. Aktuellen Stand laden und erneut prüfen.")
		}
		total, available, blocked, condition, status := before.QuantityTotal, before.QuantityAvailable, before.QuantityBlocked, before.Condition, before.Status
		if c.Action == rental.ReconcileStock {
			total, available, blocked = int64(*c.QuantityTotal), int64(*c.QuantityAvailable), int64(*c.QuantityBlocked)
			if available < before.QuantityAvailable-before.UnassignedAvailable || blocked < before.QuantityBlocked-before.UnassignedBlocked {
				return conflict("Abgleich unterschreitet den verorteten Bestand. Betroffene Mengen zuerst ausdrücklich nach Nicht zugeordnet verschieben und erneut zählen.")
			}
			condition = *c.Condition
			if total != available+blocked+before.QuantityOutstanding+before.QuantityInTransit {
				return conflict("Gesamtbestand muss verfügbarem, gesperrtem, ausgegebenem und in Transport befindlichem Material entsprechen")
			}
			switch *c.ServiceState {
			case "maintenance":
				status = "in_maintenance"
			case "retired":
				status = "retired"
			default:
				status = stockStatus(total, available, blocked, before.QuantityOutstanding, before.QuantityInTransit)
			}
		} else {
			if before.ReconciliationRequired || !stockServiceable(before) || (before.Status != "available" && before.Status != "checked_out" && before.Status != "damaged" && before.Status != "in_transit") {
				return conflict("Gerät zuerst ausdrücklich auf einsatzfähigen Zustand und Betriebsbereitschaft abgleichen")
			}
			if int64(*c.Quantity) > locationQuantity(before, c.SourceLocationID, "blocked") {
				return conflict("Freigabemenge überschreitet den gesperrten Bestand am gewählten Quellort")
			}
			if err := changeLocationBalance(ctx, tx, tenant, equipment, c.SourceLocationID, "blocked", -*c.Quantity); err != nil {
				return err
			}
			if err := changeLocationBalance(ctx, tx, tenant, equipment, c.SourceLocationID, "available", *c.Quantity); err != nil {
				return err
			}
			blocked -= int64(*c.Quantity)
			available += int64(*c.Quantity)
			status = stockStatus(total, available, blocked, before.QuantityOutstanding, before.QuantityInTransit)
		}
		if _, err := tx.Exec(ctx, `UPDATE equipment SET quantity_total=$3,quantity_available=$4,quantity_blocked=$5,condition=$6,status=$7,stock_revision=stock_revision+1,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, equipment, total, available, blocked, condition, status); err != nil {
			return err
		}
		after, err := stockLocked(ctx, tx, tenant, equipment, now)
		if err != nil {
			return err
		}
		result = rental.StockResult{OperationID: c.OperationID, Action: c.Action, Reason: c.Reason, ActorID: actor, AcceptedAt: now, Before: before, After: after}
		resultRaw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, c.OperationID, hash, resultRaw); err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			Command rental.StockCommand `json:"command"`
			Result  rental.StockResult  `json:"result"`
		}{c, result})
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, equipment, "stock."+c.Action, actor, audit); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,$4,$5)`, uuid.New(), tenant, c.OperationID, "stock."+c.Action, audit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
func decodeStockHistory(raw []byte) (rental.StockHistoryEntry, error) {
	var audit struct {
		Result      rental.StockResult  `json:"result"`
		StockResult *rental.StockResult `json:"stock_result"`
	}
	if err := json.Unmarshal(raw, &audit); err != nil {
		return rental.StockHistoryEntry{}, err
	}
	if audit.StockResult != nil {
		return rental.StockHistoryEntry{ActorID: audit.StockResult.ActorID, Reason: audit.StockResult.Reason, Result: *audit.StockResult}, nil
	}
	return rental.StockHistoryEntry{ActorID: audit.Result.ActorID, Reason: audit.Result.Reason, Result: audit.Result}, nil
}
