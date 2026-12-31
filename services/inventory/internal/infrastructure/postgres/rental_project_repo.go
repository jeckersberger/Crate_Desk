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

// lockProjectGate is always acquired before equipment rows. Returns and releases
// never acquire it because they can only reduce the commitments checked by close.
func lockProjectGate(ctx context.Context, tx pgx.Tx, tenant, project uuid.UUID) (string, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO rental_project_gates(tenant_id,project_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, tenant, project); err != nil {
		return "", err
	}
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM rental_project_gates WHERE tenant_id=$1 AND project_id=$2 FOR UPDATE`, tenant, project).Scan(&state)
	return state, err
}

// ExecuteProject serializes lifecycle changes against new project commitments.
// The master project's commercial lifecycle remains in the project service.
func (r *RentalRepo) ExecuteProject(ctx context.Context, tenant, actor uuid.UUID, c rental.ProjectCommand, verify RentalVerifier) (*rental.ProjectResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if c.OperationID == uuid.Nil || c.ProjectID == uuid.Nil {
		return nil, badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if c.Action != rental.CloseProject && c.Action != rental.OpenProject {
		return nil, badCommand("Diese Aktion ist für Projekte nicht möglich.")
	}
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var result rental.ProjectResult
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOtherOperation(ctx, tx, tenant, c.OperationID); err != nil {
			return err
		}
		var savedHash string
		var saved []byte
		var savedVersion *int64
		err := tx.QueryRow(ctx, `SELECT command_hash,result,lifecycle_version FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, c.OperationID).Scan(&savedHash, &saved, &savedVersion)
		if err == nil {
			if savedHash != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			if err := json.Unmarshal(saved, &result); err != nil {
				return err
			}
			state, err := lockProjectGate(ctx, tx, tenant, c.ProjectID)
			if err != nil {
				return err
			}
			var version int64
			if err := tx.QueryRow(ctx, `SELECT version FROM rental_project_gates WHERE tenant_id=$1 AND project_id=$2`, tenant, c.ProjectID).Scan(&version); err != nil {
				return err
			}
			if savedVersion == nil || version != *savedVersion || state != result.State {
				return conflict("Dieser Vorgang ist durch eine spätere Änderung überholt. Bitte neu laden.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := lockProjectGate(ctx, tx, tenant, c.ProjectID); err != nil {
			return err
		}
		if verify == nil {
			return conflict("Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.")
		}
		referenceKind := "project_exists"
		if c.Action == rental.OpenProject {
			referenceKind = "project_closed"
		}
		if err := verify(ctx, referenceKind, c.ProjectID); err != nil {
			return err
		}
		state := "closed"
		if c.Action == rental.CloseProject {
			var openCase bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM case_dispatches WHERE tenant_id=$1 AND project_id=$2 AND status IN ('draft','prepared','checked_out'))`, tenant, c.ProjectID).Scan(&openCase); err != nil {
				return err
			}
			if openCase {
				return conflict("Im Projekt ist noch eine Case-Ausgabe offen. Bitte zuerst abschließen oder abbrechen.")
			}
			var hasCommitments bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2 AND (checked_out>returned+returned_damaged OR (status<>'released' AND quantity>returned+returned_damaged)))`, tenant, c.ProjectID).Scan(&hasCommitments); err != nil {
				return err
			}
			if hasCommitments {
				return conflict("Im Projekt sind noch Geräte ausgegeben oder reserviert. Bitte zuerst zurücknehmen oder freigeben.")
			}
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_requirements WHERE tenant_id=$1 AND project_id=$2 AND status='pending' AND quantity>0)`, tenant, c.ProjectID).Scan(&hasCommitments); err != nil {
				return err
			}
			if hasCommitments {
				return conflict("Im Projekt ist noch Materialbedarf offen. Bitte zuerst bestätigen oder stornieren.")
			}
		} else {
			state = "open"
		}
		var version int64
		if err := tx.QueryRow(ctx, `UPDATE rental_project_gates SET state=$3,version=version+1,updated_at=NOW() WHERE tenant_id=$1 AND project_id=$2 RETURNING version`, tenant, c.ProjectID, state).Scan(&version); err != nil {
			return err
		}
		result = rental.ProjectResult{OperationID: c.OperationID, ProjectID: c.ProjectID, Action: c.Action, State: state, AcceptedAt: time.Now().UTC()}
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result,lifecycle_version) VALUES ($1,$2,$3,$4,$5)`, tenant, c.OperationID, hash, payload, version); err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			Command rental.ProjectCommand `json:"command"`
			Result  rental.ProjectResult  `json:"result"`
			ActorID uuid.UUID             `json:"actor_id"`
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
