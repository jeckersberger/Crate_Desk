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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

const requirementColumns = `id,project_id,equipment_id,kind,quantity,starts_at,ends_at,status,revision,allocation_id`

func scanRequirement(row pgx.Row) (rental.Requirement, error) {
	var r rental.Requirement
	err := row.Scan(&r.ID, &r.ProjectID, &r.EquipmentID, &r.Kind, &r.Quantity, &r.StartsAt, &r.EndsAt, &r.Status, &r.Revision, &r.AllocationID)
	return r, err
}

func (r *RentalRepo) ListRequirements(ctx context.Context, tenant uuid.UUID, project, equipment *uuid.UUID) ([]rental.Requirement, error) {
	if equipment != nil {
		var found bool
		if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2)`, tenant, *equipment).Scan(&found); err != nil {
			return nil, err
		}
		if !found {
			return nil, apperrors.ErrNotFound
		}
	}
	rows, err := r.pool.Query(ctx, `SELECT `+requirementColumns+` FROM rental_requirements WHERE tenant_id=$1 AND ($2::uuid IS NULL OR project_id=$2) AND ($3::uuid IS NULL OR equipment_id=$3) ORDER BY id`, tenant, project, equipment)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []rental.Requirement{}
	for rows.Next() {
		item, err := scanRequirement(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *RentalRepo) ExecuteRequirement(ctx context.Context, tenant, actor uuid.UUID, c rental.RequirementCommand, verify RentalVerifier) (*rental.RequirementResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if err := validateRequirement(c); err != nil {
		return nil, err
	}
	c.StartsAt = c.StartsAt.UTC()
	c.EndsAt = c.EndsAt.UTC()
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var result rental.RequirementResult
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
			if err := json.Unmarshal(saved, &result); err != nil {
				return err
			}
			var revision int64
			if err := tx.QueryRow(ctx, `SELECT revision FROM rental_requirements WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, c.RequirementID).Scan(&revision); err != nil {
				return err
			}
			if revision != result.Requirement.Revision {
				return conflict("Dieser Vorgang ist durch eine spätere Änderung überholt. Bitte neu laden.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		gate, err := lockProjectGate(ctx, tx, tenant, c.ProjectID)
		if err != nil {
			return err
		}
		if c.Status != rental.RequirementCancelled && gate != "open" {
			return conflict("Das Projekt ist abgeschlossen. Bitte zuerst das Projekt wieder öffnen.")
		}
		var total, blocked, transit int
		var active bool
		var status, condition string
		err = tx.QueryRow(ctx, `SELECT quantity_total,quantity_blocked,quantity_in_transit,is_active,status,condition FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, c.EquipmentID).Scan(&total, &blocked, &transit, &active, &status, &condition)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return err
		}
		held := heldStock{}
		if c.Status == rental.RequirementConfirmed {
			if held, err = loadHeldStock(ctx, tx, tenant, c.EquipmentID, int64(total), int64(blocked)); err != nil {
				return err
			}
			stock, err := stockSnapshot(ctx, tx, tenant, c.EquipmentID, time.Now().UTC(), false)
			if err != nil {
				return err
			}
			if stock.ReconciliationRequired {
				return conflict("Der Bestand dieses Geräts ist nicht stimmig. Bitte zuerst den Bestand prüfen und korrigieren.")
			}
		}
		existing, err := scanRequirement(tx.QueryRow(ctx, `SELECT `+requirementColumns+` FROM rental_requirements WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, c.RequirementID))
		if errors.Is(err, pgx.ErrNoRows) {
			existing = rental.Requirement{ID: c.RequirementID, ProjectID: c.ProjectID, EquipmentID: c.EquipmentID, Kind: c.Kind}
		} else if err != nil {
			return err
		}
		if existing.ProjectID != c.ProjectID || existing.EquipmentID != c.EquipmentID || existing.Kind != c.Kind {
			return conflict("Projekt und Gerät eines Materialbedarfs können nicht geändert werden. Bitte einen neuen Bedarf anlegen.")
		}
		if existing.Revision != c.ExpectedRevision {
			return conflict("Der Materialbedarf wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if existing.Revision > 0 && c.Status == rental.RequirementCancelled && c.Quantity != existing.Quantity {
			return conflict("Beim Stornieren darf die Menge nicht geändert werden. Bitte neu laden.")
		}
		if verify == nil {
			return conflict("Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.")
		}
		kind := "project"
		if c.Status == rental.RequirementCancelled {
			kind = "project_exists"
		}
		if err := verify(ctx, kind, c.ProjectID); err != nil {
			return err
		}
		a, err := loadRequirementAllocation(ctx, tx, tenant, existing.AllocationID)
		if err != nil {
			return err
		}
		packed, err := packedTotal(ctx, tx, tenant, a.ID)
		if err != nil {
			return err
		}
		if c.Status == rental.RequirementConfirmed {
			if c.Quantity > a.Quantity || a.Status == "released" {
				if err := ensurePackingAllocationOpen(ctx, tx, tenant, a.ID); err != nil {
					return err
				}
			}
			if packed != nil && c.Quantity < *packed {
				return conflict("Die Menge darf nicht kleiner sein als die bereits gepackte Menge.")
			}
			if !active || status == "retired" || status == "in_maintenance" || status == "damaged" || condition == "damaged" || condition == "decommissioned" {
				return conflict("Das Gerät ist nicht aktiv oder nicht einsatzbereit. Bitte den Zustand prüfen.")
			}
			if a.ID == uuid.Nil {
				id := uuid.New()
				a = rental.Allocation{ID: id, ProjectID: c.ProjectID, EquipmentID: c.EquipmentID, RequirementID: &c.RequirementID, SourceKind: c.Kind}
				existing.AllocationID = &id
			}
			if c.Quantity < a.CheckedOut {
				return conflict("Die Menge darf nicht kleiner sein als die bereits ausgegebene Menge.")
			}
			a.Quantity = c.Quantity
			a.StartsAt = &c.StartsAt
			a.EndsAt = &c.EndsAt
			a.Status = allocationStatus(a)
			if err := checkCapacity(ctx, tx, tenant, a, total-blocked-transit-int(held.quantity), true); err != nil {
				return held.explain(err)
			}
			if err := saveAllocation(ctx, tx, tenant, a); err != nil {
				return err
			}
		} else if a.ID != uuid.Nil {
			if packed != nil && *packed > a.CheckedOut {
				return conflict("Das Gerät ist bereits gepackt. Bitte zuerst auspacken.")
			}
			if a.Outstanding > 0 {
				return conflict("Das Gerät ist noch ausgegeben. Bitte zuerst zurücknehmen.")
			}
			a.Status = "released"
			if err := saveAllocation(ctx, tx, tenant, a); err != nil {
				return err
			}
		}
		existing.Quantity = c.Quantity
		existing.StartsAt = c.StartsAt
		existing.EndsAt = c.EndsAt
		existing.Status = c.Status
		existing.Revision++
		tag, err := tx.Exec(ctx, `INSERT INTO rental_requirements(tenant_id,id,project_id,equipment_id,kind,quantity,starts_at,ends_at,status,revision,allocation_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT(tenant_id,id) DO UPDATE SET quantity=EXCLUDED.quantity,starts_at=EXCLUDED.starts_at,ends_at=EXCLUDED.ends_at,status=EXCLUDED.status,revision=EXCLUDED.revision,allocation_id=EXCLUDED.allocation_id WHERE rental_requirements.project_id=EXCLUDED.project_id AND rental_requirements.equipment_id=EXCLUDED.equipment_id AND rental_requirements.kind=EXCLUDED.kind AND rental_requirements.revision=$12`, tenant, existing.ID, existing.ProjectID, existing.EquipmentID, existing.Kind, existing.Quantity, existing.StartsAt, existing.EndsAt, existing.Status, existing.Revision, existing.AllocationID, c.ExpectedRevision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict("Der Materialbedarf wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		result = rental.RequirementResult{OperationID: c.OperationID, Requirement: existing, AcceptedAt: time.Now().UTC()}
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES ($1,$2,$3,$4)`, tenant, c.OperationID, hash, payload); err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			Command    rental.RequirementCommand `json:"command"`
			Result     rental.RequirementResult  `json:"result"`
			Allocation rental.Allocation         `json:"allocation"`
		}{c, result, a})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES ($1,$2,$3,'rental.requirement',$4,$5)`, uuid.New(), tenant, c.EquipmentID, actor, audit); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES ($1,$2,$3,'rental.requirement',$4)`, uuid.New(), tenant, c.OperationID, audit)
		return err
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, conflict("Der Materialbedarf wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		return nil, err
	}
	return &result, nil
}

func validateRequirement(c rental.RequirementCommand) error {
	if c.OperationID == uuid.Nil || c.RequirementID == uuid.Nil || c.ProjectID == uuid.Nil || c.EquipmentID == uuid.Nil {
		return badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if c.Kind != rental.RequirementReservation && c.Kind != rental.RequirementPacklist {
		return badCommand("Die Herkunft des Materialbedarfs ist ungültig. Bitte neu laden.")
	}
	if c.Status != rental.RequirementPending && c.Status != rental.RequirementConfirmed && c.Status != rental.RequirementCancelled {
		return badCommand("Der Status des Materialbedarfs ist ungültig. Bitte neu laden.")
	}
	if c.Quantity <= 0 || c.Quantity > 2147483647 {
		return badCommand("Die Menge muss eine ganze Zahl größer als 0 sein.")
	}
	if c.ExpectedRevision < 0 || c.ExpectedRevision == 9223372036854775807 {
		return badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if c.StartsAt.IsZero() || c.EndsAt.IsZero() || !c.EndsAt.After(c.StartsAt) {
		return badCommand("Das Ende muss nach dem Beginn liegen.")
	}
	return nil
}
