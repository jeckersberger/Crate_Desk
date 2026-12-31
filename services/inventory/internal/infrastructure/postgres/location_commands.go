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

func ValidateLocationCommand(c rental.LocationCommand) error {
	if c.OperationID == uuid.Nil || c.Action != rental.MoveStock || c.ExpectedRevision == nil || *c.ExpectedRevision < 0 || *c.ExpectedRevision == 9223372036854775807 || c.Quantity <= 0 || int64(c.Quantity) > 2147483647 || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 2000 {
		return badCommand("Bitte eine Menge größer als 0 und einen Grund angeben.")
	}
	if c.StockClass != "available" && c.StockClass != "blocked" {
		return badCommand("Bitte verfügbaren oder gesperrten Bestand wählen.")
	}
	if (c.FromLocationID != nil && *c.FromLocationID == uuid.Nil) || (c.ToLocationID != nil && *c.ToLocationID == uuid.Nil) {
		return badCommand("Der Lagerplatz ist ungültig. Bitte die Auswahl prüfen.")
	}
	if (c.FromLocationID == nil && c.ToLocationID == nil) || (c.FromLocationID != nil && c.ToLocationID != nil && *c.FromLocationID == *c.ToLocationID) {
		return badCommand("Quelle und Ziel müssen verschieden sein.")
	}
	return nil
}

func (r *RentalRepo) ExecuteLocation(ctx context.Context, tenant, actor, equipment uuid.UUID, c rental.LocationCommand, verify RentalVerifier) (*rental.LocationResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if equipment == uuid.Nil {
		return nil, badCommand("Bitte ein Gerät auswählen.")
	}
	if err := ValidateLocationCommand(c); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(struct {
		ActorID     uuid.UUID              `json:"actor_id"`
		EquipmentID uuid.UUID              `json:"equipment_id"`
		Command     rental.LocationCommand `json:"command"`
	}{actor, equipment, c})
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var result rental.LocationResult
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
		now := time.Now().UTC()
		before, err := stockLocked(ctx, tx, tenant, equipment, now)
		if err != nil {
			return err
		}
		if before.StockRevision != *c.ExpectedRevision {
			return conflict("Der Bestand wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if before.ReconciliationRequired {
			return conflict("Der Bestand dieses Geräts ist nicht stimmig. Bitte zuerst den Bestand prüfen und korrigieren.")
		}
		if err := verifyLocation(ctx, verify, c.FromLocationID, true); err != nil {
			return err
		}
		if err := verifyLocation(ctx, verify, c.ToLocationID, false); err != nil {
			return err
		}
		if locationQuantity(before, c.FromLocationID, c.StockClass) < int64(c.Quantity) {
			return conflict("Am gewählten Lagerplatz ist nicht genug Bestand.")
		}
		if c.StockClass == "available" {
			prepared, err := caseSourcePrepared(ctx, tx, tenant, equipment, c.FromLocationID)
			if err != nil {
				return err
			}
			if locationQuantity(before, c.FromLocationID, "available")-prepared < int64(c.Quantity) {
				return conflict("Dieser Bestand ist für eine Case-Ausgabe vorbereitet. Bitte anderen Lagerplatz wählen oder die Vorbereitung abbrechen.")
			}
		}
		if err := changeLocationBalance(ctx, tx, tenant, equipment, c.FromLocationID, c.StockClass, -c.Quantity); err != nil {
			return err
		}
		if err := changeLocationBalance(ctx, tx, tenant, equipment, c.ToLocationID, c.StockClass, c.Quantity); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE equipment SET stock_revision=stock_revision+1,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, equipment); err != nil {
			return err
		}
		after, err := stockLocked(ctx, tx, tenant, equipment, now)
		if err != nil {
			return err
		}
		result = rental.LocationResult{OperationID: c.OperationID, Action: c.Action, EquipmentID: equipment, ActorID: actor, AcceptedAt: now, Reason: c.Reason, StockClass: c.StockClass, Quantity: c.Quantity, FromLocationID: c.FromLocationID, ToLocationID: c.ToLocationID, Before: before, After: after}
		receipt, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, c.OperationID, hash, receipt); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,'stock.move_stock',$4,$5)`, uuid.New(), tenant, equipment, actor, receipt); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,'stock.move_stock',$4)`, uuid.New(), tenant, c.OperationID, receipt)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *RentalRepo) LocationHistory(ctx context.Context, tenant, equipment uuid.UUID, limit int) ([]rental.LocationResult, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if limit < 1 || limit > 100 {
		return nil, badCommand("limit must be between 1 and 100")
	}
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2)`, tenant, equipment).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, apperrors.ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT details FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND action='stock.move_stock' ORDER BY created_at DESC,id DESC LIMIT $3`, tenant, equipment, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := []rental.LocationResult{}
	for rows.Next() {
		var raw []byte
		var result rental.LocationResult
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, rows.Err()
}
