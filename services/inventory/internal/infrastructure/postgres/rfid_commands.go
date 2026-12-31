package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
)

func ValidateRFIDCommand(c rfid.Command) (rfid.Command, error) {
	c.Reason = strings.TrimSpace(c.Reason)
	if c.OperationID == uuid.Nil || c.ExpectedRevision == nil || *c.ExpectedRevision < 0 || *c.ExpectedRevision == 9223372036854775807 || c.Reason == "" || len(c.Reason) > 2000 {
		return c, badCommand("operation_id, expected_revision und ein Grund (maximal 2000 UTF-8-Bytes) sind erforderlich")
	}
	switch c.Action {
	case rfid.Bind:
		if c.RFIDTag == nil {
			return c, badCommand("rfid_tag ist für bind erforderlich")
		}
		tag := rfid.CanonicalTag(*c.RFIDTag)
		if len(tag) < 2 || len(tag) > 128 || len(tag)%2 != 0 {
			return c, badCommand("RFID EPC benötigt 2 bis 128 gerade Hex-Zeichen")
		}
		for _, ch := range tag {
			if ch < '0' || ch > '9' {
				if ch < 'A' || ch > 'F' {
					return c, badCommand("RFID EPC enthält ungültige Hex-Zeichen")
				}
			}
		}
		c.RFIDTag = &tag
	case rfid.Unbind:
		if c.RFIDTag != nil {
			return c, badCommand("unbind darf kein rfid_tag enthalten")
		}
	default:
		return c, badCommand("Ungültiger RFID-Befehl")
	}
	return c, nil
}

func rfidSnapshot(row pgx.Row, equipment uuid.UUID) (rfid.Snapshot, error) {
	s := rfid.Snapshot{EquipmentID: equipment}
	err := row.Scan(&s.RFIDRevision, &s.RFIDTag)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, apperrors.ErrNotFound
	}
	return s, err
}

func (r *RentalRepo) RFID(ctx context.Context, tenant, equipment uuid.UUID) (*rfid.Snapshot, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	s, err := rfidSnapshot(r.pool.QueryRow(ctx, `SELECT rfid_revision,NULLIF(rfid_tag,'') FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, equipment), equipment)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *RentalRepo) ExecuteRFID(ctx context.Context, tenant, actor, equipment uuid.UUID, c rfid.Command) (*rfid.Result, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if equipment == uuid.Nil {
		return nil, badCommand("equipment_id erforderlich")
	}
	rawCommand := c
	var err error
	c, err = ValidateRFIDCommand(c)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(struct {
		ActorID     uuid.UUID    `json:"actor_id"`
		EquipmentID uuid.UUID    `json:"equipment_id"`
		Command     rfid.Command `json:"command"`
	}{actor, equipment, rawCommand})
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var result rfid.Result
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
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
		if err := requireOwn(ctx, tx, tenant, equipment); err != nil {
			return err
		}
		before, err := rfidSnapshot(tx.QueryRow(ctx, `SELECT rfid_revision,NULLIF(rfid_tag,'') FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, equipment), equipment)
		if err != nil {
			return err
		}
		if before.RFIDRevision != *c.ExpectedRevision {
			return conflict("RFID-Zuordnung wurde geändert. Aktuellen Stand laden und erneut prüfen.")
		}
		if c.Action == rfid.Bind && before.RFIDTag != nil && rfid.CanonicalTag(*before.RFIDTag) == *c.RFIDTag {
			return conflict("RFID EPC ist bereits diesem Gerät zugeordnet")
		}
		if c.Action == rfid.Unbind && before.RFIDTag == nil {
			return conflict("Gerät hat keine RFID-Zuordnung")
		}
		var next *string
		if c.Action == rfid.Bind {
			next = c.RFIDTag
		}
		if _, err := tx.Exec(ctx, `UPDATE equipment SET rfid_tag=$3,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, equipment, next); err != nil {
			return err
		}
		after, err := rfidSnapshot(tx.QueryRow(ctx, `SELECT rfid_revision,NULLIF(rfid_tag,'') FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, equipment), equipment)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		result = rfid.Result{OperationID: c.OperationID, Action: c.Action, Reason: c.Reason, ActorID: actor, AcceptedAt: now, Before: before, After: after}
		resultRaw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, c.OperationID, hash, resultRaw); err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			Command rfid.Command `json:"command"`
			Result  rfid.Result  `json:"result"`
		}{c, result})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, equipment, "rfid."+c.Action, actor, audit); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES($1,$2,$3,$4,$5)`, uuid.New(), tenant, c.OperationID, "rfid."+c.Action, audit)
		return err
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "rfid") {
			return nil, conflict("RFID EPC ist bereits einem anderen Gerät zugeordnet")
		}
		return nil, err
	}
	return &result, nil
}
