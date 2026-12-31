package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

type PackingLifecycleVerifier func(context.Context, uuid.UUID, uuid.UUID, string, string) error

// The caller holds the project gate before locking a packing gate. All packing
// and commitment mutations use that same project lock, including absent gates.
func lockPackingGate(ctx context.Context, tx pgx.Tx, tenant, project, packlist uuid.UUID) (string, int64, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO rental_packing_gates(tenant_id,packlist_id,project_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, tenant, packlist, project); err != nil {
		return "", 0, err
	}
	var actualProject uuid.UUID
	var state string
	var version int64
	err := tx.QueryRow(ctx, `SELECT project_id,state,version FROM rental_packing_gates WHERE tenant_id=$1 AND packlist_id=$2 FOR UPDATE`, tenant, packlist).Scan(&actualProject, &state, &version)
	if err != nil {
		return "", 0, err
	}
	if actualProject != project {
		return "", 0, conflict("Die Packliste gehört zu einem anderen Projekt. Bitte neu laden.")
	}
	return state, version, nil
}

// Changes to a bound allocation cannot invalidate an accepted packing close.
// The caller already holds its project gate; no reverse lock acquisition is needed.
func ensurePackingAllocationOpen(ctx context.Context, tx pgx.Tx, tenant, allocation uuid.UUID) error {
	var closed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_packing_items p JOIN rental_packing_gates g ON g.tenant_id=p.tenant_id AND g.packlist_id=p.packlist_id WHERE p.tenant_id=$1 AND p.allocation_id=$2 AND p.status='active' AND g.state='closed')`, tenant, allocation).Scan(&closed)
	if err != nil {
		return err
	}
	if closed {
		return conflict("Die Packliste ist abgeschlossen. Bitte zuerst wieder öffnen.")
	}
	return nil
}

func (r *RentalRepo) ExecutePackingLifecycle(ctx context.Context, tenant, actor uuid.UUID, c rental.PackingLifecycleCommand, verify RentalVerifier, verifyPacking PackingLifecycleVerifier) (*rental.PackingLifecycleResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if c.OperationID == uuid.Nil || c.ProjectID == uuid.Nil || c.PacklistID == uuid.Nil {
		return nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if c.Action != rental.ClosePacking && c.Action != rental.OpenPacking {
		return nil, badCommand("Diese Aktion ist für Packlisten nicht möglich.")
	}
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var result rental.PackingLifecycleResult
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOtherOperation(ctx, tx, tenant, c.OperationID); err != nil {
			return err
		}
		var savedHash string
		var saved []byte
		replayErr := tx.QueryRow(ctx, `SELECT command_hash,result FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, c.OperationID).Scan(&savedHash, &saved)
		if replayErr != nil && !errors.Is(replayErr, pgx.ErrNoRows) {
			return replayErr
		}
		if replayErr == nil && savedHash != hash {
			return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
		}
		if _, err := lockProjectGate(ctx, tx, tenant, c.ProjectID); err != nil {
			return err
		}
		state, version, err := lockPackingGate(ctx, tx, tenant, c.ProjectID, c.PacklistID)
		if err != nil {
			return err
		}
		if replayErr == nil {
			if err := json.Unmarshal(saved, &result); err != nil {
				return err
			}
			if state != result.State || version != result.Version {
				return conflict("Dieser Vorgang ist durch eine spätere Änderung überholt. Bitte neu laden.")
			}
			return nil
		}
		if verify == nil || verifyPacking == nil {
			return conflict("Die Packliste konnte nicht geprüft werden. Bitte später erneut versuchen.")
		}
		if err := verify(ctx, "project_exists", c.ProjectID); err != nil {
			return err
		}
		if c.Action == rental.ClosePacking && state == "closed" {
			return conflict("Die Packliste ist bereits abgeschlossen. Bitte neu laden.")
		}
		if err := verifyPacking(ctx, c.PacklistID, c.ProjectID, c.Action, state); err != nil {
			return err
		}
		target := "open"
		if c.Action == rental.ClosePacking {
			var unsettled bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_packing_items p JOIN rental_allocations a ON a.tenant_id=p.tenant_id AND a.id=p.allocation_id WHERE p.tenant_id=$1 AND p.packlist_id=$2 AND p.status='active' AND (a.checked_out<>a.returned+a.returned_damaged OR (a.status<>'released' AND a.checked_out<>a.quantity) OR p.quantity_packed<>a.checked_out))`, tenant, c.PacklistID).Scan(&unsettled); err != nil {
				return err
			}
			if unsettled {
				return conflict("Die Packliste enthält noch Geräte, die nicht ausgegeben oder nicht zurückgegeben sind.")
			}
			target = "closed"
		}
		if err := tx.QueryRow(ctx, `UPDATE rental_packing_gates SET state=$3,version=version+1,updated_at=NOW() WHERE tenant_id=$1 AND packlist_id=$2 RETURNING version`, tenant, c.PacklistID, target).Scan(&version); err != nil {
			return err
		}
		result = rental.PackingLifecycleResult{OperationID: c.OperationID, Action: c.Action, ProjectID: c.ProjectID, PacklistID: c.PacklistID, State: target, Version: version, AcceptedAt: time.Now().UTC()}
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result,lifecycle_version) VALUES ($1,$2,$3,$4,$5)`, tenant, c.OperationID, hash, payload, version); err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			Command rental.PackingLifecycleCommand `json:"command"`
			Result  rental.PackingLifecycleResult  `json:"result"`
			ActorID uuid.UUID                      `json:"actor_id"`
		}{c, result, actor})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES ($1,$2,$3,$4,$5)`, uuid.New(), tenant, c.OperationID, "rental."+c.Action, audit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
