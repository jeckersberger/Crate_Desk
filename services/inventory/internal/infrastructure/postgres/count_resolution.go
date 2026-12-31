package postgres

import (
	"bytes"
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

// CountResolutionIdentity uses the identical typed command hash as execution.
// The response command is the submitted JSON object (key order is immaterial).
func CountResolutionIdentity(tenant, actor, op uuid.UUID, request rental.CountResolve) (uuid.UUID, string, string, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return uuid.Nil, "", "", apperrors.ErrUnauthorized
	}
	if op == uuid.Nil {
		return uuid.Nil, "", "", badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if request.CountID == nil {
		var c rental.CountCreate
		if err := json.Unmarshal(request.Command, &c); err != nil {
			return uuid.Nil, "", "", badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
		}
		if err := ValidateCountCreate(c); err != nil {
			return uuid.Nil, "", "", err
		}
		if c.OperationID != op {
			return uuid.Nil, "", "", badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
		}
		id := uuid.NewSHA1(tenant, []byte("stock-count:"+op.String()))
		return id, "create", countHash(actor, id, "create", c), nil
	}
	var c rental.CountCommand
	if err := json.Unmarshal(request.Command, &c); err != nil {
		return uuid.Nil, "", "", badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if err := ValidateCountCommand(c); err != nil {
		return uuid.Nil, "", "", err
	}
	if c.OperationID != op || *request.CountID == uuid.Nil {
		return uuid.Nil, "", "", badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	return *request.CountID, c.Action, countHash(actor, *request.CountID, c.Action, c), nil
}
func (r *RentalRepo) ResolveCount(ctx context.Context, tenant, actor, op uuid.UUID, request rental.CountResolve) (*rental.CountResolution, error) {
	id, action, hash, err := CountResolutionIdentity(tenant, actor, op, request)
	if err != nil {
		return nil, err
	}
	var result rental.CountResolution
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOtherOperation(ctx, tx, tenant, op); err != nil {
			return err
		}
		var savedHash string
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT command_hash,result FROM stock_count_resolutions WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&savedHash, &raw)
		if err == nil {
			if savedHash != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			if err = json.Unmarshal(raw, &result); err != nil {
				return err
			}
			if !sameCountResolutionCommand(result.Command, request.Command) {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		receipt, err := replayCount(ctx, tx, tenant, op, hash)
		if err != nil {
			return err
		}
		result = rental.CountResolution{OperationID: op, CountID: id, ActorID: actor, TenantID: tenant, Action: action, Outcome: "cancelled", CommandHash: hash, ResolvedAt: time.Now().UTC(), Command: request.Command, Receipt: receipt}
		if receipt != nil {
			result.Outcome = "accepted"
		}
		raw, err = json.Marshal(result)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO stock_count_resolutions(tenant_id,operation_id,command_hash,outcome,result) VALUES($1,$2,$3,$4,$5)`, tenant, op, hash, result.Outcome, raw)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func sameCountResolutionCommand(a, b json.RawMessage) bool {
	canonical := func(raw json.RawMessage) []byte {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		if decoder.Decode(&value) != nil {
			return nil
		}
		encoded, _ := json.Marshal(value)
		return encoded
	}
	return bytes.Equal(canonical(a), canonical(b))
}
