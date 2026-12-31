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
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

func ValidateWarehouseCommand(c rental.WarehouseCommand) error {
	if c.OperationID == uuid.Nil || c.ExpectedRevision < 0 || c.ExpectedRevision == math.MaxInt64 || c.Quantity < 1 || c.Quantity > math.MaxInt32 || (c.LocationID != nil && *c.LocationID == uuid.Nil) || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 2000 || len(c.Reference) > 200 || !utf8.ValidString(c.Reason) || !utf8.ValidString(c.Reference) {
		return badCommand("Bitte Menge, Lagerplatz, Grund und Referenz prüfen.")
	}
	if c.Action != rental.ReceiveStock && c.Action != rental.BlockStock {
		return badCommand("Diese Lagerbuchung ist nicht möglich.")
	}
	switch c.Condition {
	case "operational", "good", "fair":
		if c.Action == rental.BlockStock {
			return badCommand("Zum Sperren bitte „beschädigt“ oder „stillgelegt“ als Zustand wählen.")
		}
	case "damaged", "decommissioned":
	default:
		return badCommand("Der Zustand ist ungültig. Bitte einen Zustand auswählen.")
	}
	return nil
}
func warehouseIdentity(tenant, actor, equipment uuid.UUID, c rental.WarehouseCommand) (string, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return "", apperrors.ErrUnauthorized
	}
	if equipment == uuid.Nil {
		return "", badCommand("Bitte ein Gerät auswählen.")
	}
	if err := ValidateWarehouseCommand(c); err != nil {
		return "", err
	}
	return countHash(actor, equipment, "warehouse."+c.Action, c), nil
}
func warehouseLock(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, tenant.String()+":"+op.String())
	return err
}

// Older command families share the UUID namespace but must not interpret a
// warehouse cancellation as an accepted rental receipt. Reject before mutation.
func lockOtherOperation(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID) error {
	if err := warehouseLock(ctx, tx, tenant, op); err != nil {
		return err
	}
	var claimed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM case_dispatch_operations WHERE tenant_id=$1 AND operation_id=$2)`, tenant, op).Scan(&claimed); err != nil {
		return err
	}
	if claimed {
		return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM warehouse_operation_claims WHERE tenant_id=$1 AND operation_id=$2)`, tenant, op).Scan(&claimed); err != nil {
		return err
	}
	if claimed {
		return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
	}
	return nil
}
func warehouseClaim(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID, hash string) error {
	var saved string
	err := tx.QueryRow(ctx, `SELECT command_hash FROM warehouse_operation_claims WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&saved)
	if err == nil {
		if saved != hash {
			return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var exists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM stock_count_resolutions WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM flightcase_operations WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM flightcase_resolutions WHERE tenant_id=$1 AND operation_id=$2 UNION ALL SELECT 1 FROM case_dispatch_operations WHERE tenant_id=$1 AND operation_id=$2)`, tenant, op).Scan(&exists)
	if err != nil {
		return err
	}
	if exists {
		return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO warehouse_operation_claims(tenant_id,operation_id,command_hash) VALUES($1,$2,$3)`, tenant, op, hash)
	return err
}
func warehouseSaved(ctx context.Context, tx pgx.Tx, tenant, op uuid.UUID) (*rental.WarehouseReceipt, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT result FROM warehouse_receipts WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result rental.WarehouseReceipt
	err = json.Unmarshal(raw, &result)
	return &result, err
}
func (r *RentalRepo) ExecuteWarehouse(ctx context.Context, tenant, actor, equipment uuid.UUID, c rental.WarehouseCommand, verify RentalVerifier) (result *rental.WarehouseReceipt, err error) {
	hash, err := warehouseIdentity(tenant, actor, equipment, c)
	if err != nil {
		return nil, err
	}
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := warehouseLock(ctx, tx, tenant, c.OperationID); err != nil {
			return err
		}
		if err := warehouseClaim(ctx, tx, tenant, c.OperationID, hash); err != nil {
			return err
		}
		var e error
		result, e = warehouseSaved(ctx, tx, tenant, c.OperationID)
		if e != nil || result != nil {
			return e
		}
		var cancelled bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM warehouse_resolutions WHERE tenant_id=$1 AND operation_id=$2)`, tenant, c.OperationID).Scan(&cancelled); e != nil {
			return e
		}
		if cancelled {
			return conflict("Dieser Vorgang wurde abgebrochen. Bitte neu laden und erneut ausführen.")
		}
		if e = requireOwn(ctx, tx, tenant, equipment); e != nil && c.Action == rental.ReceiveStock {
			return e
		}
		now := time.Now().UTC()
		before, e := stockLocked(ctx, tx, tenant, equipment, now)
		if e != nil {
			return e
		}
		if before.StockRevision != c.ExpectedRevision {
			return conflict("Der Bestand wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if before.ReconciliationRequired || !before.IsActive {
			return conflict("Das Gerät ist nicht aktiv oder sein Bestand ist nicht stimmig. Bitte zuerst aktivieren oder den Bestand korrigieren.")
		}
		class := "blocked"
		if c.Action == rental.ReceiveStock && (c.Condition == "operational" || c.Condition == "good" || c.Condition == "fair") {
			class = "available"
			if !stockServiceable(before) {
				return conflict("Das Gerät ist nicht einsatzbereit. Bitte den Zugang als beschädigt buchen oder zuerst den Zustand ändern.")
			}
		}
		if e = verifyLocation(ctx, verify, c.LocationID, c.Action == rental.BlockStock); e != nil {
			return e
		}
		total, available, blocked := before.QuantityTotal, before.QuantityAvailable, before.QuantityBlocked
		if c.Action == rental.ReceiveStock {
			if total > math.MaxInt32-c.Quantity {
				return conflict("Die Menge ist zu groß. Bitte die Menge prüfen.")
			}
			total += c.Quantity
			if class == "available" {
				available += c.Quantity
			} else {
				blocked += c.Quantity
			}
		} else {
			if locationQuantity(before, c.LocationID, "available") < c.Quantity {
				return conflict("Am gewählten Lagerplatz ist nicht genug verfügbar.")
			}
			available -= c.Quantity
			blocked += c.Quantity
			if e = changeLocationBalance(ctx, tx, tenant, equipment, c.LocationID, "available", -int(c.Quantity)); e != nil {
				return e
			}
		}
		if e = changeLocationBalance(ctx, tx, tenant, equipment, c.LocationID, class, int(c.Quantity)); e != nil {
			return e
		}
		status := before.Status
		if status != "in_maintenance" && status != "retired" {
			status = stockStatus(total, available, blocked, before.QuantityOutstanding, before.QuantityInTransit)
		}
		if _, e = tx.Exec(ctx, `UPDATE equipment SET quantity_total=$3,quantity_available=$4,quantity_blocked=$5,status=$6,stock_revision=stock_revision+1,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, equipment, total, available, blocked, status); e != nil {
			return e
		}
		after, e := stockLocked(ctx, tx, tenant, equipment, now)
		if e != nil {
			return e
		}
		result = &rental.WarehouseReceipt{OperationID: c.OperationID, TenantID: tenant, EquipmentID: equipment, ActorID: actor, Action: c.Action, AcceptedAt: now, LocationID: c.LocationID, Quantity: c.Quantity, Condition: c.Condition, StockClass: class, Reason: c.Reason, Reference: c.Reference, Before: before, After: after}
		raw, _ := json.Marshal(result)
		var manifest map[string]json.RawMessage
		_ = json.Unmarshal(raw, &manifest)
		delete(manifest, "sha256")
		delete(manifest, "manifest_json")
		result.ManifestJSON, result.SHA256 = caseManifest(manifest)
		raw, e = json.Marshal(result)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO warehouse_receipts(tenant_id,operation_id,equipment_id,actor_id,accepted_at,result) VALUES($1,$2,$3,$4,$5,$6)`, tenant, c.OperationID, equipment, actor, now, raw); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, c.OperationID, hash, raw); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, equipment, "warehouse."+c.Action, actor, raw); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,$4,$5)`, uuid.New(), tenant, c.OperationID, "warehouse."+c.Action, raw)
		return e
	})
	return
}
