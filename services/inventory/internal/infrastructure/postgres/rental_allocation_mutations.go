package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func saveAllocation(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, a rental.Allocation) error {
	prepared, outstanding, claimErr := caseAllocationClaims(ctx, tx, tenant, a.ID)
	if claimErr != nil {
		return claimErr
	}
	if int64(a.Quantity-a.CheckedOut) < prepared || int64(a.Outstanding) < outstanding || a.Status == "released" && (prepared > 0 || outstanding > 0) {
		return conflict("Diese Menge ist für eine Case-Ausgabe vorbereitet oder damit ausgegeben. Bitte über die Case-Ausgabe ändern.")
	}
	_, err := tx.Exec(ctx, `INSERT INTO rental_allocations(id,tenant_id,project_id,equipment_id,quantity,checked_out,returned,returned_damaged,starts_at,ends_at,status,notes,requirement_id,source_kind,consumed) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) ON CONFLICT(id) DO UPDATE SET quantity=EXCLUDED.quantity,checked_out=EXCLUDED.checked_out,returned=EXCLUDED.returned,returned_damaged=EXCLUDED.returned_damaged,starts_at=EXCLUDED.starts_at,ends_at=EXCLUDED.ends_at,status=EXCLUDED.status,notes=EXCLUDED.notes,consumed=EXCLUDED.consumed`, a.ID, tenant, a.ProjectID, a.EquipmentID, a.Quantity, a.CheckedOut, a.Returned, a.ReturnedDamaged, a.StartsAt, a.EndsAt, a.Status, a.Notes, a.RequirementID, a.SourceKind, a.Consumed)
	return err
}

func allocationStatus(a rental.Allocation) string {
	if a.Outstanding > 0 {
		if a.Returned+a.ReturnedDamaged > 0 {
			return "partial_return"
		}
		return "checked_out"
	}
	if a.CheckedOut > 0 && a.CheckedOut == a.Returned+a.ReturnedDamaged {
		return "returned"
	}
	return "planned"
}

// selectAllocations validates selectors and infers only an unambiguous project.
// Callers already hold the equipment row, serializing every allocation mutation.
func selectAllocations(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, c *rental.Command, consumable bool) ([]rental.Allocation, error) {
	if c.ProjectID == nil {
		open := `checked_out>returned+returned_damaged`
		if consumable {
			open = `consumed>0`
		}
		query := `SELECT DISTINCT project_id FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND ` + open
		args := []any{tenant, c.EquipmentID}
		if c.AllocationID != nil {
			query += ` AND id=$3`
			args = append(args, *c.AllocationID)
		}
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		var projects []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			projects = append(projects, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if consumable && len(projects) != 1 {
			return nil, conflict("Dieses Verbrauchsmaterial wurde für kein oder mehrere Projekte ausgegeben. Bitte das Projekt auswählen, von dem etwas übrig ist.")
		}
		if len(projects) != 1 {
			return nil, conflict("Das Gerät ist für kein oder mehrere Projekte ausgegeben. Bitte das Projekt auswählen.")
		}
		c.ProjectID = &projects[0]
	}
	query := `SELECT ` + allocationColumns + ` FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2 AND equipment_id=$3`
	args := []any{tenant, *c.ProjectID, c.EquipmentID}
	if c.AllocationID != nil {
		query += ` AND id=$4`
		args = append(args, *c.AllocationID)
	} else if c.Action == rental.Allocate || c.Action == rental.Release {
		query += ` AND requirement_id IS NULL`
	}
	query += ` ORDER BY starts_at NULLS FIRST,id`
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	allocations := []rental.Allocation{}
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			return nil, err
		}
		allocations = append(allocations, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(allocations) == 0 {
		if c.Action == rental.Checkout && c.SourceUnassigned && c.AllocationID == nil {
			allocations = append(allocations, rental.Allocation{ID: uuid.New(), ProjectID: *c.ProjectID, EquipmentID: c.EquipmentID, Quantity: c.Quantity, SourceKind: "manual"})
		} else if c.Action == rental.Allocate && c.AllocationID == nil {
			allocations = append(allocations, rental.Allocation{ID: uuid.New(), ProjectID: *c.ProjectID, EquipmentID: c.EquipmentID, SourceKind: "manual"})
		} else {
			return nil, conflict("Dieses Gerät ist dem Projekt nicht zugeordnet.")
		}
	} else if c.Action == rental.Checkout && c.SourceUnassigned && c.AllocationID == nil {
		allocations = append(allocations, rental.Allocation{ID: uuid.New(), ProjectID: *c.ProjectID, EquipmentID: c.EquipmentID, Quantity: c.Quantity, SourceKind: "manual"})
	}
	if c.Action == rental.Allocate || c.Action == rental.Release {
		if allocations[0].RequirementID != nil {
			return nil, conflict("Diese Zuordnung stammt aus dem Materialbedarf des Projekts. Bitte dort ändern.")
		}
	}
	return allocations, nil
}

type allocationEffect struct {
	AllocationID uuid.UUID         `json:"allocation_id"`
	Quantity     int               `json:"quantity"`
	Before       rental.Allocation `json:"before"`
	After        rental.Allocation `json:"after"`
}

func mutateAllocations(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, c *rental.Command, consumable bool, total, available, blocked int, effects *[]allocationEffect) (rental.Allocation, int, int, error) {
	selected, err := selectAllocations(ctx, tx, tenant, c, consumable)
	if err != nil {
		return rental.Allocation{}, available, blocked, err
	}
	if c.Action == rental.Allocate || c.Action == rental.Release {
		a := selected[0]
		packed, err := packedTotal(ctx, tx, tenant, a.ID)
		if err != nil {
			return a, available, blocked, err
		}
		if c.Action == rental.Allocate {
			held, err := loadHeldStock(ctx, tx, tenant, c.EquipmentID, int64(total), int64(blocked))
			if err != nil {
				return a, available, blocked, err
			}
			if c.Quantity > a.Quantity || a.Status == "released" {
				if err := ensurePackingAllocationOpen(ctx, tx, tenant, a.ID); err != nil {
					return a, available, blocked, err
				}
			}
			if packed != nil && c.Quantity < *packed {
				return a, available, blocked, conflict("Die Menge darf nicht kleiner sein als die bereits gepackte Menge.")
			}
			if c.Quantity < a.CheckedOut {
				return a, available, blocked, conflict("Die Menge darf nicht kleiner sein als die bereits ausgegebene Menge.")
			}
			a.Quantity = c.Quantity
			a.StartsAt = c.StartsAt
			a.EndsAt = c.EndsAt
			a.Notes = c.Notes
			a.Status = allocationStatus(a)
			if err := checkCapacity(ctx, tx, tenant, a, total-blocked-int(held.quantity), true); err != nil {
				return a, available, blocked, held.explain(err)
			}
		} else {
			if packed != nil && *packed > a.CheckedOut {
				return a, available, blocked, conflict("Das Gerät ist bereits gepackt. Bitte zuerst auspacken.")
			}
			if a.Outstanding != 0 {
				return a, available, blocked, conflict("Das Gerät ist noch ausgegeben. Bitte zuerst zurücknehmen.")
			}
			a.Status = "released"
		}
		return a, available, blocked, saveAllocation(ctx, tx, tenant, a)
	}
	if c.Action == rental.Checkout && c.Quantity > available {
		return rental.Allocation{}, available, blocked, conflict("Es ist nicht genug einsatzbereiter Bestand verfügbar.")
	}
	freeUnprepared := int64(available)
	// Holds stop material on its way out only; a return is always possible.
	held := heldStock{}
	if c.Action == rental.Checkout {
		if held, err = loadHeldStock(ctx, tx, tenant, c.EquipmentID, int64(total), int64(blocked)); err != nil {
			return rental.Allocation{}, available, blocked, err
		}
		freeUnprepared -= held.quantity
		if int64(c.Quantity) > freeUnprepared {
			return rental.Allocation{}, available, blocked, held.conflict()
		}
		prepared, err := remainingPreparedStock(ctx, tx, tenant, c.EquipmentID)
		if err != nil {
			return rental.Allocation{}, available, blocked, err
		}
		freeUnprepared -= prepared
		if freeUnprepared < 0 {
			freeUnprepared = 0
		}
	}
	left := c.Quantity
	mutated := []rental.Allocation{}
	for _, a := range selected {
		if left == 0 {
			break
		}
		if a.Status == "released" {
			continue
		}
		count := a.Outstanding
		if consumable {
			count = a.Consumed
		}
		casePrepared, caseOutstanding, claimErr := caseAllocationClaims(ctx, tx, tenant, a.ID)
		if claimErr != nil {
			return a, available, blocked, claimErr
		}
		count -= int(caseOutstanding)
		unbound := false
		if c.Action == rental.Checkout {
			count = a.Quantity - a.CheckedOut
			count -= int(casePrepared)
			packed, err := packedTotal(ctx, tx, tenant, a.ID)
			if err != nil {
				return a, available, blocked, err
			}
			if packed != nil && *packed-a.CheckedOut < count {
				count = *packed - a.CheckedOut
			}
			unbound = packed == nil
			if unbound && int64(count) > freeUnprepared {
				count = int(freeUnprepared)
			}
		}
		if count <= 0 {
			continue
		}
		if count > left {
			count = left
		}
		before := a
		if c.Action == rental.Checkout {
			a.CheckedOut += count
			available -= count
			if consumable {
				a.Returned += count
				a.Consumed += count
				total -= count
			}
			if unbound {
				freeUnprepared -= int64(count)
			}
			now := time.Now().UTC()
			if a.StartsAt != nil && a.StartsAt.After(now) {
				a.StartsAt = &now
			}
		} else if consumable {
			a.Consumed -= count
			total += count
			if c.Disposition == rental.Damaged {
				a.Returned -= count
				a.ReturnedDamaged += count
				blocked += count
			} else {
				available += count
			}
		} else if c.Disposition == rental.Damaged {
			a.ReturnedDamaged += count
			blocked += count
		} else {
			a.Returned += count
			available += count
		}
		a.Outstanding = a.CheckedOut - a.Returned - a.ReturnedDamaged
		a.Status = allocationStatus(a)
		mutated = append(mutated, a)
		*effects = append(*effects, allocationEffect{AllocationID: a.ID, Quantity: count, Before: before, After: a})
		left -= count
	}
	if left != 0 && consumable && c.Action == rental.Checkin {
		return rental.Allocation{}, available, blocked, conflict("Es kann nicht mehr zurückgelegt werden, als für dieses Projekt ausgegeben wurde. Bitte die Menge prüfen.")
	}
	if left != 0 {
		return rental.Allocation{}, available, blocked, conflict("Die Menge ist größer als die offene Menge für dieses Projekt. Bitte die Menge prüfen.")
	}
	if available < 0 || blocked < 0 || available+blocked > total {
		return rental.Allocation{}, available, blocked, conflict("Der Bestand dieses Geräts ist nicht stimmig. Bitte zuerst den Bestand prüfen und korrigieren.")
	}
	for _, a := range mutated {
		if err := saveAllocation(ctx, tx, tenant, a); err != nil {
			return a, available, blocked, err
		}
	}
	if c.Action == rental.Checkout {
		for i, a := range mutated {
			// Material handed out without any plan is a new promise.
			unplanned := (*effects)[i].Before.Status == ""
			if consumable {
				// Issuing reserved consumables shrinks promise and stock alike.
				if unplanned {
					if err := checkUnplannedConsumption(ctx, tx, tenant, a, total-blocked-int(held.quantity)); err != nil {
						return a, available, blocked, held.explain(err)
					}
				}
				continue
			}
			if err := checkCapacity(ctx, tx, tenant, a, total-blocked-int(held.quantity), unplanned); err != nil {
				return a, available, blocked, held.explain(err)
			}
		}
	}
	return aggregateAllocations(tenant, *c.ProjectID, c.EquipmentID, mutated), available, blocked, nil
}

func aggregateAllocations(tenant, project, equipment uuid.UUID, allocations []rental.Allocation) rental.Allocation {
	if len(allocations) == 1 {
		return allocations[0]
	}
	aggregate := rental.Allocation{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("rental-aggregate:"+tenant.String()+":"+project.String()+":"+equipment.String())), ProjectID: project, EquipmentID: equipment, SourceKind: "aggregate"}
	for _, a := range allocations {
		aggregate.Quantity += a.Quantity
		aggregate.CheckedOut += a.CheckedOut
		aggregate.Returned += a.Returned
		aggregate.ReturnedDamaged += a.ReturnedDamaged
		aggregate.Outstanding += a.Outstanding
		aggregate.Consumed += a.Consumed
		if a.StartsAt != nil && (aggregate.StartsAt == nil || a.StartsAt.Before(*aggregate.StartsAt)) {
			aggregate.StartsAt = a.StartsAt
		}
		if a.EndsAt != nil && (aggregate.EndsAt == nil || a.EndsAt.After(*aggregate.EndsAt)) {
			aggregate.EndsAt = a.EndsAt
		}
	}
	aggregate.Status = allocationStatus(aggregate)
	return aggregate
}

func loadRequirementAllocation(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, id *uuid.UUID) (rental.Allocation, error) {
	if id == nil {
		return rental.Allocation{}, nil
	}
	a, err := scanAllocation(tx.QueryRow(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND id=$2`, tenant, *id))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, conflict("Die Reservierung zu diesem Materialbedarf fehlt. Bitte neu laden.")
	}
	return a, err
}
