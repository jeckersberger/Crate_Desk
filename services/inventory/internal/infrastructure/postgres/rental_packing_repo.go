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

type PackingVerifier func(context.Context, uuid.UUID, uuid.UUID) error

const packingColumns = `id,packlist_id,project_id,equipment_id,allocation_id,quantity_packed,revision,status,snapshot_allocation`

func scanPacking(row pgx.Row) (rental.PackingLine, error) {
	var p rental.PackingLine
	var snapshot []byte
	if err := row.Scan(&p.ID, &p.PacklistID, &p.ProjectID, &p.EquipmentID, &p.AllocationID, &p.QuantityPacked, &p.Revision, &p.Status, &snapshot); err != nil {
		return p, err
	}
	err := json.Unmarshal(snapshot, &p.Allocation)
	return p, err
}

func (r *RentalRepo) ListPacking(ctx context.Context, tenant uuid.UUID, project, packlist *uuid.UUID) ([]rental.PackingLine, error) {
	rows, err := r.pool.Query(ctx, `SELECT p.id,p.packlist_id,p.project_id,p.equipment_id,p.allocation_id,p.quantity_packed,p.revision,p.status,
 CASE WHEN p.status='removed' THEN p.snapshot_allocation ELSE to_jsonb(a)||jsonb_build_object('outstanding',a.checked_out-a.returned-a.returned_damaged) END
 FROM rental_packing_items p JOIN rental_allocations a ON a.id=p.allocation_id AND a.tenant_id=p.tenant_id
 WHERE p.tenant_id=$1 AND ($2::uuid IS NULL OR p.project_id=$2) AND ($3::uuid IS NULL OR p.packlist_id=$3) ORDER BY p.id`, tenant, project, packlist)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []rental.PackingLine{}
	for rows.Next() {
		p, err := scanPacking(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (r *RentalRepo) ExecutePacking(ctx context.Context, tenant, actor uuid.UUID, c rental.PackingCommand, verify RentalVerifier, verifyPacking PackingVerifier) (*rental.PackingResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if err := validatePacking(c); err != nil {
		return nil, err
	}
	encoded, _ := json.Marshal(c)
	sum := sha256.Sum256(encoded)
	hash := hex.EncodeToString(sum[:])
	var result rental.PackingResult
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
			if err := tx.QueryRow(ctx, `SELECT revision FROM rental_packing_items WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, c.ItemID).Scan(&revision); err != nil {
				return err
			}
			if revision != result.Packing.Revision {
				return conflict("Dieser Vorgang ist durch eine spätere Änderung überholt. Bitte neu laden.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		state, err := lockProjectGate(ctx, tx, tenant, c.ProjectID)
		if err != nil {
			return err
		}
		if c.Action != rental.UnbindPacking && state != "open" {
			return conflict("Das Projekt ist abgeschlossen. Bitte zuerst das Projekt wieder öffnen.")
		}
		packingState, _, err := lockPackingGate(ctx, tx, tenant, c.ProjectID, c.PacklistID)
		if err != nil {
			return err
		}
		if packingState != "open" {
			return conflict("Die Packliste ist abgeschlossen. Bitte zuerst wieder öffnen.")
		}
		var equipmentID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT equipment_id FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2 AND id=$3`, tenant, c.ProjectID, c.AllocationID).Scan(&equipmentID); errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		} else if err != nil {
			return err
		}
		var available, total, blocked int
		var equipmentStatus, condition string
		var active bool
		if err := tx.QueryRow(ctx, `SELECT quantity_available,quantity_total,quantity_blocked,status,condition,is_active FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, equipmentID).Scan(&available, &total, &blocked, &equipmentStatus, &condition, &active); errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		} else if err != nil {
			return err
		}
		a, err := scanAllocation(tx.QueryRow(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2 AND id=$3`, tenant, c.ProjectID, c.AllocationID))
		if err != nil {
			return err
		}
		p, err := scanPacking(tx.QueryRow(ctx, `SELECT `+packingColumns+` FROM rental_packing_items WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, c.ItemID))
		if errors.Is(err, pgx.ErrNoRows) {
			if c.Action != rental.BindPacking {
				return apperrors.ErrNotFound
			}
			p = rental.PackingLine{ID: c.ItemID, PacklistID: c.PacklistID, ProjectID: c.ProjectID, EquipmentID: equipmentID, AllocationID: c.AllocationID}
		} else if err != nil {
			return err
		}
		if p.ProjectID != c.ProjectID || p.PacklistID != c.PacklistID || p.AllocationID != c.AllocationID || p.EquipmentID != equipmentID {
			return conflict("Die Packposition gehört zu einer anderen Packliste oder Zuordnung. Bitte neu laden.")
		}
		casePrepared, caseOutstanding, claimErr := caseAllocationClaims(ctx, tx, tenant, c.AllocationID)
		if claimErr != nil {
			return claimErr
		}
		if casePrepared > 0 || caseOutstanding > 0 {
			return conflict("Dieses Gerät ist in einem vorbereiteten oder ausgegebenen Case. Bitte über die Case-Ausgabe buchen.")
		}
		if p.Revision != c.ExpectedRevision {
			return conflict("Die Packposition wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if verifyPacking == nil || verify == nil {
			return conflict("Die Packliste konnte nicht geprüft werden. Bitte später erneut versuchen.")
		}
		kind := "project"
		if c.Action == rental.UnbindPacking {
			kind = "project_exists"
		}
		if err := verify(ctx, kind, c.ProjectID); err != nil {
			return err
		}
		if err := verifyPacking(ctx, c.PacklistID, c.ProjectID); err != nil {
			return err
		}
		switch c.Action {
		case rental.BindPacking:
			if p.Revision != 0 {
				return conflict("Diese Packposition gibt es bereits. Bitte neu laden.")
			}
			if a.Status == "released" {
				return conflict("Die Reservierung wurde bereits freigegeben und kann nicht auf die Packliste.")
			}
			p.Status = "active"
			p.QuantityPacked = a.CheckedOut
		case rental.SetPacked:
			if p.Status != "active" || a.Status == "released" {
				return conflict("Die Packposition oder ihre Reservierung ist nicht mehr aktiv. Bitte neu laden.")
			}
			if c.QuantityPacked < a.CheckedOut || c.QuantityPacked > a.Quantity {
				return conflict("Die gepackte Menge muss zwischen der ausgegebenen und der reservierten Menge liegen.")
			}
			if c.QuantityPacked > p.QuantityPacked {
				if !active || equipmentStatus == "retired" || equipmentStatus == "in_maintenance" || equipmentStatus == "damaged" || condition == "damaged" || condition == "decommissioned" {
					return conflict("Das Gerät ist nicht aktiv oder nicht einsatzbereit. Bitte den Zustand prüfen.")
				}
				prepared, err := remainingPreparedStock(ctx, tx, tenant, equipmentID)
				if err != nil {
					return err
				}
				held, err := loadHeldStock(ctx, tx, tenant, equipmentID, int64(total), int64(blocked))
				if err != nil {
					return err
				}
				if prepared+int64(c.QuantityPacked-p.QuantityPacked) > int64(available)-held.quantity {
					if held.quantity > 0 {
						return held.conflict()
					}
					return conflict("Es ist nicht genug Bestand frei; ein Teil ist bereits für andere Packlisten oder Cases gepackt.")
				}
			}
			p.QuantityPacked = c.QuantityPacked
		case rental.UnbindPacking:
			if p.Status != "active" {
				return conflict("Die Packposition wurde bereits entfernt. Bitte neu laden.")
			}
			if p.QuantityPacked != 0 || a.CheckedOut != 0 {
				return conflict("Die Packposition ist bereits gepackt oder ausgegeben und kann nicht entfernt werden.")
			}
			p.Status = "removed"
		}
		p.Revision++
		p.Allocation = a
		snapshot, err := json.Marshal(a)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO rental_packing_items(tenant_id,id,packlist_id,project_id,equipment_id,allocation_id,quantity_packed,revision,status,snapshot_allocation) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(tenant_id,id) DO UPDATE SET quantity_packed=EXCLUDED.quantity_packed,revision=EXCLUDED.revision,status=EXCLUDED.status,snapshot_allocation=EXCLUDED.snapshot_allocation WHERE rental_packing_items.packlist_id=EXCLUDED.packlist_id AND rental_packing_items.project_id=EXCLUDED.project_id AND rental_packing_items.allocation_id=EXCLUDED.allocation_id AND rental_packing_items.revision=$11`, tenant, p.ID, p.PacklistID, p.ProjectID, p.EquipmentID, p.AllocationID, p.QuantityPacked, p.Revision, p.Status, snapshot, c.ExpectedRevision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict("Die Packposition wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		result = rental.PackingResult{OperationID: c.OperationID, Action: c.Action, Packing: p, AcceptedAt: time.Now().UTC()}
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES ($1,$2,$3,$4)`, tenant, c.OperationID, hash, payload); err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			Command rental.PackingCommand `json:"command"`
			Result  rental.PackingResult  `json:"result"`
		}{c, result})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES ($1,$2,$3,'rental.packing',$4,$5)`, uuid.New(), tenant, equipmentID, actor, audit); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES ($1,$2,$3,'rental.packing',$4)`, uuid.New(), tenant, c.OperationID, audit)
		return err
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, conflict("Diese Zuordnung steht bereits auf einer Packliste.")
		}
		return nil, err
	}
	return &result, nil
}

func validatePacking(c rental.PackingCommand) error {
	if c.OperationID == uuid.Nil || c.ItemID == uuid.Nil || c.PacklistID == uuid.Nil || c.ProjectID == uuid.Nil || c.AllocationID == uuid.Nil {
		return badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if c.ExpectedRevision < 0 || c.ExpectedRevision == 9223372036854775807 || c.QuantityPacked < 0 || c.QuantityPacked > 2147483647 {
		return badCommand("Die Menge oder der Stand der Packposition ist ungültig. Bitte neu laden.")
	}
	switch c.Action {
	case rental.BindPacking:
		if c.ExpectedRevision != 0 || c.QuantityPacked != 0 {
			return badCommand("Eine neue Packposition darf keine gepackte Menge enthalten. Bitte neu laden.")
		}
	case rental.SetPacked:
	case rental.UnbindPacking:
		if c.QuantityPacked != 0 {
			return badCommand("Beim Entfernen einer Packposition darf keine Menge angegeben werden.")
		}
	default:
		return badCommand("Diese Aktion ist für Packlisten nicht möglich.")
	}
	return nil
}

// Callers hold the equipment lock shared with packing mutations.
func packedTotal(ctx context.Context, tx pgx.Tx, tenant, allocation uuid.UUID) (*int, error) {
	var quantity int
	err := tx.QueryRow(ctx, `SELECT quantity_packed FROM rental_packing_items WHERE tenant_id=$1 AND allocation_id=$2 AND status='active'`, tenant, allocation).Scan(&quantity)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &quantity, nil
}

// Caller holds the equipment lock. Prepared material is part of available stock,
// but cannot be prepared again or issued against an unbound allocation.
func remainingPreparedStock(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID) (int64, error) {
	var quantity int64
	err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(p.quantity_packed-a.checked_out),0)
 FROM rental_packing_items p JOIN rental_allocations a ON a.tenant_id=p.tenant_id AND a.id=p.allocation_id
 WHERE p.tenant_id=$1 AND p.equipment_id=$2 AND p.status='active'`, tenant, equipment).Scan(&quantity)
	if err == nil {
		var cases int64
		cases, err = casePreparedStock(ctx, tx, tenant, equipment)
		quantity += cases
	}
	return quantity, err
}
