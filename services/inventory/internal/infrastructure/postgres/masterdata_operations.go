package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func executeMasterdata[T any](ctx context.Context, r *RentalRepo, tenant, actor, operation, target uuid.UUID, action string, command any, apply func(pgx.Tx) (T, error)) (T, error) {
	var result T
	if tenant == uuid.Nil || actor == uuid.Nil {
		return result, apperrors.ErrUnauthorized
	}
	if operation == uuid.Nil {
		return result, badCommand("operation_id erforderlich")
	}
	raw, err := json.Marshal(struct {
		Actor   uuid.UUID `json:"actor"`
		Action  string    `json:"action"`
		Target  uuid.UUID `json:"target"`
		Command any       `json:"command"`
	}{actor, action, target, command})
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOtherOperation(ctx, tx, tenant, operation); err != nil {
			return err
		}
		var savedHash string
		var saved []byte
		err := tx.QueryRow(ctx, `SELECT command_hash,result FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, operation).Scan(&savedHash, &saved)
		if err == nil {
			if savedHash != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			return json.Unmarshal(saved, &result)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		result, err = apply(tx)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, operation, hash, payload); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,$4,$5)`, uuid.New(), tenant, operation, "inventory."+action, payload)
		return err
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "barcode") {
				return result, conflict("Barcode bereits vergeben")
			}
			if pgErr.Code == "23503" {
				return result, apperrors.ErrNotFound
			}
		}
		return result, err
	}
	return result, nil
}

func checkCategory(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	var found uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE`, tenant, *id).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	return err
}

func checkType(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	var active bool
	err := tx.QueryRow(ctx, `SELECT COALESCE(is_active,false) FROM equipment_types WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE`, tenant, *id).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !active {
		return conflict("Gerätetyp ist nicht aktiv")
	}
	return nil
}

const barcodeSuffix = "-{YEAR}-{SEQ:05d}"

// barcodePrefix keeps the devices of different companies apart, so a borrowed
// device rarely has the same code as an own one. Companies that already have
// labels with EQP keep that prefix.
func barcodePrefix(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (string, error) {
	const legacy = "EQP"
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM barcode_ranges WHERE tenant_id=$1 AND pattern=$2) OR EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND barcode LIKE 'EQP-%')`, tenant, legacy+barcodeSuffix).Scan(&used); err != nil {
		return "", err
	}
	if used {
		return legacy, nil
	}
	return companyPrefix(tenant), nil
}

// companyPrefix derives three easily readable characters from the company ID.
func companyPrefix(tenant uuid.UUID) string {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // without 0, O, 1 and I
	sum := sha256.Sum256(tenant[:])
	prefix := []byte{alphabet[sum[0]%32], alphabet[sum[1]%32], alphabet[sum[2]%32]}
	if string(prefix) == "EQP" {
		prefix[0] = 'F'
	}
	return string(prefix)
}

func allocateBarcode(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (string, error) {
	prefix, err := barcodePrefix(ctx, tx, tenant)
	if err != nil {
		return "", err
	}
	pattern := prefix + barcodeSuffix
	if _, err := tx.Exec(ctx, `INSERT INTO barcode_ranges(tenant_id,pattern) VALUES($1,$2) ON CONFLICT(tenant_id,pattern) DO NOTHING`, tenant, pattern); err != nil {
		return "", err
	}
	var next int64
	if err := tx.QueryRow(ctx, `SELECT next_sequence FROM barcode_ranges WHERE tenant_id=$1 AND pattern=$2 FOR UPDATE`, tenant, pattern).Scan(&next); err != nil {
		return "", err
	}
	year := time.Now().UTC().Year()
	for steps := 0; steps < 10000 && next < math.MaxInt32; steps++ {
		barcode := fmt.Sprintf("%s-%04d-%05d", prefix, year, next)
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND barcode=$2)`, tenant, barcode).Scan(&exists); err != nil {
			return "", err
		}
		next++
		if exists {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE barcode_ranges SET next_sequence=$3,last_allocated_at=NOW() WHERE tenant_id=$1 AND pattern=$2`, tenant, pattern, next); err != nil {
			return "", err
		}
		return barcode, nil
	}
	return "", conflict("Kein freier Barcode im Nummernkreis")
}

func equipmentAudit(ctx context.Context, tx pgx.Tx, tenant, actor, id uuid.UUID, action string, result any) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, id, action, actor, raw)
	return err
}

func typeAudit(ctx context.Context, tx pgx.Tx, tenant, actor, id uuid.UUID, action string, result any) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO equipment_type_history(id,tenant_id,equipment_type_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, id, action, actor, raw)
	return err
}

func lockedEquipment(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*domain.Equipment, error) {
	e, err := scanEquipment(tx.QueryRow(ctx, `SELECT `+equipmentColumns+` FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	return e, err
}

func lockedType(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*domain.EquipmentType, error) {
	et, err := scanTypeWithSummary(tx.QueryRow(ctx, `SELECT `+typeReadColumns+typeReadFrom+` WHERE et.tenant_id=$1 AND et.id=$2 FOR UPDATE OF et`, tenant, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	return et, err
}
