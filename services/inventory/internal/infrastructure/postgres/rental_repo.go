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
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// RentalVerifier verifies references through their owning authenticated service.
type RentalVerifier func(context.Context, string, uuid.UUID) error
type RentalRepo struct{ pool *pgxpool.Pool }

func NewRentalRepo(pool *pgxpool.Pool) *RentalRepo { return &RentalRepo{pool: pool} }
func conflict(message string) error                { return apperrors.Wrap(apperrors.ErrConflict, message) }
func badCommand(message string) error              { return apperrors.Wrap(apperrors.ErrBadRequest, message) }

const allocationColumns = `id, project_id, equipment_id, quantity, checked_out, returned, returned_damaged, starts_at, ends_at, status, notes, requirement_id, source_kind, consumed`

func scanAllocation(row pgx.Row) (rental.Allocation, error) {
	var a rental.Allocation
	err := row.Scan(&a.ID, &a.ProjectID, &a.EquipmentID, &a.Quantity, &a.CheckedOut, &a.Returned, &a.ReturnedDamaged, &a.StartsAt, &a.EndsAt, &a.Status, &a.Notes, &a.RequirementID, &a.SourceKind, &a.Consumed)
	a.Outstanding = a.CheckedOut - a.Returned - a.ReturnedDamaged
	return a, err
}

// List returns a project's plans, or only outstanding allocations of equipment.
func (r *RentalRepo) List(ctx context.Context, tenant, id uuid.UUID, byProject bool) ([]rental.Allocation, error) {
	query := `SELECT ` + allocationColumns + ` FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND checked_out > returned+returned_damaged ORDER BY id`
	if byProject {
		query = `SELECT ` + allocationColumns + ` FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2 ORDER BY id`
	}
	rows, err := r.pool.Query(ctx, query, tenant, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []rental.Allocation{}
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

// Execute serializes operation retries and all stock decisions on the equipment row.
func (r *RentalRepo) Execute(ctx context.Context, tenant, actor uuid.UUID, c rental.Command, verify RentalVerifier) (*rental.Result, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if err := validateCommand(c); err != nil {
		return nil, err
	}
	if c.StartsAt != nil {
		normalized := c.StartsAt.UTC()
		c.StartsAt = &normalized
	}
	if c.EndsAt != nil {
		normalized := c.EndsAt.UTC()
		c.EndsAt = &normalized
	}
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	var result rental.Result
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOtherOperation(ctx, tx, tenant, c.OperationID); err != nil {
			return err
		}
		var storedHash string
		var stored []byte
		err := tx.QueryRow(ctx, `SELECT command_hash,result FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, c.OperationID).Scan(&storedHash, &stored)
		if err == nil {
			if storedHash != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			return json.Unmarshal(stored, &result)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if c.Action == rental.Allocate || c.Action == rental.Checkout {
			state, err := lockProjectGate(ctx, tx, tenant, *c.ProjectID)
			if err != nil {
				return err
			}
			if state != "open" {
				return conflict("Das Projekt ist abgeschlossen. Bitte zuerst das Projekt wieder öffnen.")
			}
		}
		var total, available, blocked, transit int
		var status, condition, kind string
		var active bool
		var movementBefore *rental.StockSnapshot
		err = tx.QueryRow(ctx, `SELECT quantity_total,quantity_available,quantity_blocked,quantity_in_transit,status,condition,is_active,kind FROM equipment WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, c.EquipmentID, tenant).Scan(&total, &available, &blocked, &transit, &status, &condition, &active, &kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return err
		}
		if c.Action == rental.Allocate || c.Action == rental.Checkout {
			if !active || status == "retired" || status == "in_maintenance" || status == "damaged" || condition == "damaged" || condition == "decommissioned" {
				return conflict("Das Gerät ist nicht aktiv oder nicht einsatzbereit. Bitte den Zustand prüfen.")
			}
			if verify == nil {
				return conflict("Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.")
			}
			if err := verify(ctx, "project", *c.ProjectID); err != nil {
				return err
			}
		}
		if c.Action == rental.Checkout || c.Action == rental.Checkin || c.Action == rental.Allocate {
			snapshot, err := stockLocked(ctx, tx, tenant, c.EquipmentID, time.Now().UTC())
			if err != nil {
				return err
			}
			if snapshot.ReconciliationRequired {
				return conflict("Der Bestand dieses Geräts ist nicht stimmig. Bitte zuerst den Bestand prüfen und korrigieren.")
			}
			if c.Action == rental.Checkout || c.Action == rental.Checkin {
				movementBefore = &snapshot
			}
			if c.Action == rental.Checkout {
				if err := selectCheckoutSource(snapshot, &c); err != nil {
					return err
				}
				caseSource, err := caseSourcePrepared(ctx, tx, tenant, c.EquipmentID, c.LocationID)
				if err != nil {
					return err
				}
				if dispatchLocationBalance(snapshot, c.LocationID)-caseSource < int64(c.Quantity) {
					return conflict("Dieser Bestand ist für eine Case-Ausgabe vorbereitet. Bitte anderen Lagerplatz wählen oder die Vorbereitung abbrechen.")
				}
				if err := checkCleaned(ctx, tx, tenant, c.EquipmentID, snapshot.QuantityAvailable, int64(c.Quantity)); err != nil {
					return err
				}
			}
			if err := verifyLocation(ctx, verify, c.LocationID, c.Action == rental.Checkout); err != nil {
				return err
			}
		}
		var effects []allocationEffect
		consumable := kind == domain.KindConsumable
		a, nextAvailable, nextBlocked, err := mutateAllocations(ctx, tx, tenant, &c, consumable, total-transit, available, blocked, &effects)
		if err != nil {
			return err
		}
		available, blocked = nextAvailable, nextBlocked
		if c.Action == rental.Checkout || c.Action == rental.Checkin {
			class, delta := "available", c.Quantity
			if c.Action == rental.Checkout {
				delta = -delta
			} else if c.Disposition == rental.Damaged {
				class = "blocked"
			}
			if consumable {
				total += delta
			}
			if err := changeLocationBalance(ctx, tx, tenant, c.EquipmentID, c.LocationID, class, delta); err != nil {
				return err
			}
			if status != "retired" && status != "in_maintenance" {
				status = stockStatus(int64(total), int64(available), int64(blocked), int64(total-available-blocked-transit), int64(transit))
			}
			if c.Action == rental.Checkin && !consumable {
				for _, effect := range effects {
					if err := recordTurnaround(ctx, tx, tenant, c.OperationID, effect.After, effect.Quantity, c.Disposition == rental.Damaged, time.Now().UTC()); err != nil {
						return err
					}
					if err := recordCleaning(ctx, tx, tenant, c.OperationID, effect.After, effect.Quantity, c.Disposition == rental.Damaged, time.Now().UTC()); err != nil {
						return err
					}
				}
			}
			_, err = tx.Exec(ctx, `UPDATE equipment SET quantity_available=$3,quantity_blocked=$4,status=$5,quantity_total=$6,updated_at=NOW() WHERE id=$1 AND tenant_id=$2`, c.EquipmentID, tenant, available, blocked, status, total)
			if err != nil {
				return err
			}
		}
		acceptedAt := time.Now().UTC()
		result = rental.Result{OperationID: c.OperationID, Action: c.Action, Allocation: a, QuantityAvailable: available, QuantityBlocked: blocked, AcceptedAt: acceptedAt}
		if c.Action == rental.Checkout {
			result.FromLocationID = c.LocationID
		}
		if c.Action == rental.Checkin {
			result.ToLocationID = c.LocationID
		}
		if err := tx.QueryRow(ctx, `SELECT stock_revision FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, c.EquipmentID).Scan(&result.StockRevision); err != nil {
			return err
		}
		var stockAudit *rental.StockResult
		if movementBefore != nil {
			after, err := stockLocked(ctx, tx, tenant, c.EquipmentID, acceptedAt)
			if err != nil {
				return err
			}
			reason := strings.TrimSpace(c.Notes)
			if reason == "" {
				reason = movementReason(c.Action, consumable)
			}
			stockAudit = &rental.StockResult{OperationID: c.OperationID, Action: c.Action, Reason: reason, ActorID: actor, AcceptedAt: acceptedAt, Before: *movementBefore, After: after}
		}
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES ($1,$2,$3,$4)`, tenant, c.OperationID, hash, payload); err != nil {
			return err
		}
		auditPayload, err := json.Marshal(struct {
			Command     rental.Command      `json:"command"`
			Result      rental.Result       `json:"result"`
			StockResult *rental.StockResult `json:"stock_result,omitempty"`
			Effects     []allocationEffect  `json:"allocation_effects,omitempty"`
		}{c, result, stockAudit, effects})
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES ($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, c.EquipmentID, "rental."+c.Action, actor, auditPayload); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES ($1,$2,$3,$4,$5)`, uuid.New(), tenant, c.OperationID, "rental."+c.Action, auditPayload)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func validateCommand(c rental.Command) error {
	if c.SourceUnassigned && (c.Action != rental.Checkout || c.LocationID != nil) {
		return badCommand("„Nicht zugeordnet“ ist nur bei der Ausgabe und nicht zusammen mit einem Lagerplatz möglich.")
	}
	if c.Quantity > 2147483647 {
		return badCommand("Die Menge ist zu groß. Bitte die Menge prüfen.")
	}
	if c.OperationID == uuid.Nil || c.EquipmentID == uuid.Nil {
		return badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	if c.ProjectID != nil && *c.ProjectID == uuid.Nil {
		return badCommand("Das Projekt ist ungültig. Bitte die Auswahl prüfen.")
	}
	if c.LocationID != nil && *c.LocationID == uuid.Nil {
		return badCommand("Der Lagerplatz ist ungültig. Bitte die Auswahl prüfen.")
	}
	if c.AllocationID != nil && *c.AllocationID == uuid.Nil {
		return badCommand("Die Reservierung ist ungültig. Bitte neu laden.")
	}
	switch c.Action {
	case rental.Allocate, rental.Checkout, rental.Checkin:
		if c.Quantity < 1 {
			return badCommand("Die Menge muss größer als 0 sein.")
		}
	case rental.Release:
		if c.Quantity != 0 {
			return badCommand("Beim Freigeben darf keine Menge angegeben werden.")
		}
	default:
		return badCommand("Diese Buchungsart ist nicht möglich.")
	}
	if c.Action != rental.Checkin && c.ProjectID == nil {
		return badCommand("Bitte ein Projekt auswählen.")
	}
	if c.StartsAt != nil && c.EndsAt != nil && !c.EndsAt.After(*c.StartsAt) {
		return badCommand("Das Ende muss nach dem Beginn liegen.")
	}
	if c.Action == rental.Checkin {
		if c.Disposition != rental.Serviceable && c.Disposition != rental.Damaged {
			return badCommand("Bei der Rückgabe bitte „einsatzbereit“ oder „beschädigt“ wählen.")
		}
	} else if c.Disposition != "" {
		return badCommand("Der Zustand kann nur bei der Rückgabe angegeben werden.")
	}
	if c.Action != rental.Allocate && (c.StartsAt != nil || c.EndsAt != nil) {
		return badCommand("Ein Zeitraum kann nur bei der Reservierung angegeben werden.")
	}
	if (c.Action == rental.Allocate || c.Action == rental.Release) && c.LocationID != nil {
		return badCommand("Ein Lagerplatz kann nur bei Ausgabe oder Rückgabe angegeben werden.")
	}
	if c.Action == rental.Release && c.Notes != "" {
		return badCommand("Beim Freigeben darf keine Notiz angegeben werden.")
	}
	return nil
}

// Capacity is evaluated at every interval boundary, avoiding false conflicts for
// sequential bookings. Outstanding overdue material extends its commitment.
// Promises (planning) also respect preparation times. Handing out material that
// was already promised does not: the warehouse decides, and a buffer configured
// later must not stop an accepted booking at the gate.
func checkCapacity(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, candidate rental.Allocation, capacity int, planning bool) error {
	now := time.Now().UTC()
	plan := turnaroundPlan{}
	consumable, err := isConsumable(ctx, tx, tenant, candidate.EquipmentID)
	if err != nil {
		return err
	}
	plan.consumable = consumable
	if planning {
		if plan, err = loadTurnaroundPlan(ctx, tx, tenant, candidate.EquipmentID, now); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND id<>$3 AND status<>'released'`, tenant, candidate.EquipmentID, candidate.ID)
	if err != nil {
		return err
	}
	allocations := []rental.Allocation{candidate}
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			rows.Close()
			return err
		}
		allocations = append(allocations, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	window := plan.commitment(candidate, now)
	if window.quantity > 0 && commitmentPeak(plan.commitments(allocations, now), window.start, window.end) > int64(capacity) {
		if err := plan.loanConflict(window); err != nil {
			return err
		}
		if plan.applies() {
			return conflict("Zeitraum kollidiert mit zugesagtem Bestand einschließlich Rüst- und Pufferzeit")
		}
		return conflict("Im gewählten Zeitraum ist nicht genug Bestand frei.")
	}
	return nil
}
