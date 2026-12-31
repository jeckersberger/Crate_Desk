package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"time"
)

// HTTP validates strict wire fields before calling this typed normalization.
func FlightcaseResolveCommand(c rental.FlightcaseResolve) (op uuid.UUID, command any, err error) {
	if c.Action == "create" {
		if c.CaseID != nil {
			return op, nil, badCommand("create requires null case_id")
		}
		var value rental.FlightcaseCreate
		if err = json.Unmarshal(c.Command, &value); err == nil {
			err = ValidateFlightcaseCreate(value)
		}
		return value.OperationID, value, err
	}
	if c.CaseID == nil || *c.CaseID == uuid.Nil {
		return op, nil, badCommand("Bitte ein Case auswählen.")
	}
	if c.Action == "check" {
		var value rental.FlightcaseCheck
		if err = json.Unmarshal(c.Command, &value); err == nil {
			err = ValidateFlightcaseCheck(value)
		}
		return value.OperationID, value, err
	}
	if c.Action == "replace" || c.Action == "archive" {
		var value rental.FlightcaseCommand
		if err = json.Unmarshal(c.Command, &value); err == nil {
			err = ValidateFlightcaseCommand(value)
		}
		if value.Action != c.Action {
			err = badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
		}
		return value.OperationID, value, err
	}
	return op, nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
}
func (r *RentalRepo) ResolveFlightcaseOperation(ctx context.Context, tenant, actor, op uuid.UUID, c rental.FlightcaseResolve) (result *rental.FlightcaseResolution, err error) {
	original, command, err := FlightcaseResolveCommand(c)
	if err != nil {
		return nil, err
	}
	if original != op || op == uuid.Nil {
		return nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	id := uuid.Nil
	if c.CaseID != nil {
		id = *c.CaseID
	}
	hash := countHash(actor, id, c.Action, command)
	result = &rental.FlightcaseResolution{}
	err = database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if e := caseLock(ctx, tx, tenant, op); e != nil {
			return e
		}
		var saved string
		var raw []byte
		e := tx.QueryRow(ctx, `SELECT command_hash,result FROM flightcase_resolutions WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&saved, &raw)
		if e == nil {
			if saved != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			return json.Unmarshal(raw, result)
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		*result = rental.FlightcaseResolution{OperationID: op, CaseID: c.CaseID, TenantID: tenant, ActorID: actor, Action: c.Action, Outcome: "cancelled", ResolvedAt: time.Now().UTC(), Command: c.Command, Receipt: json.RawMessage("null")}
		e = tx.QueryRow(ctx, `SELECT command_hash,result FROM flightcase_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, op).Scan(&saved, &raw)
		if e == nil {
			if saved != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			result.Outcome = "accepted"
			result.Receipt = raw
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		raw, e = json.Marshal(result)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO flightcase_resolutions(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, op, hash, raw)
		return e
	})
	return
}
