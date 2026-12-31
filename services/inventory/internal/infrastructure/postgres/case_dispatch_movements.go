package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sort"
	"time"
)

func dispatchMove(ctx context.Context, tx pgx.Tx, tenant, actor, parent uuid.UUID, d *rental.CaseDispatch, c rental.CaseDispatchCommand, now time.Time, verify RentalVerifier) ([]rental.CaseDispatchMovement, error) {
	movements := []rental.CaseDispatchMovement{}
	revisions := map[uuid.UUID]int64{}
	for _, s := range c.ExpectedStockRevisions {
		revisions[s.EquipmentID] = s.ExpectedRevision
	}
	returns := map[uuid.UUID]rental.CaseDispatchReturn{}
	for _, l := range c.Returns {
		returns[l.EquipmentID] = l
	}
	indexes := []int{}
	for i, l := range d.Lines {
		if c.Action == "checkout" {
			indexes = append(indexes, i)
		} else if _, ok := returns[l.EquipmentID]; ok {
			indexes = append(indexes, i)
		}
	}
	if c.Action == "return" && len(indexes) != len(returns) {
		return nil, badCommand("Ein zurückgegebenes Gerät gehört nicht zu diesem Case. Bitte die Auswahl prüfen.")
	}
	if len(revisions) != len(indexes) {
		return nil, badCommand("Die Bestandsdaten passen nicht zu den Geräten im Case. Bitte neu laden.")
	}
	sort.Slice(indexes, func(i, j int) bool {
		return d.Lines[indexes[i]].EquipmentID.String() < d.Lines[indexes[j]].EquipmentID.String()
	})
	for _, i := range indexes {
		l := &d.Lines[i]
		child := uuid.NewSHA1(parent, []byte("case-movement:"+l.EquipmentID.String()))
		if err := lockOtherOperation(ctx, tx, tenant, child); err != nil {
			return nil, err
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2)`, tenant, child).Scan(&used); err != nil {
			return nil, err
		}
		if used {
			return nil, conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
		}
		before, err := stockLocked(ctx, tx, tenant, l.EquipmentID, now)
		if err != nil {
			return nil, err
		}
		revision, ok := revisions[l.EquipmentID]
		if !ok || before.StockRevision != revision {
			return nil, conflict("Der Bestand wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if before.ReconciliationRequired {
			return nil, conflict("Der Bestand dieses Geräts ist nicht stimmig. Bitte zuerst den Bestand prüfen und korrigieren.")
		}
		a, err := scanAllocation(tx.QueryRow(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND id=$2`, tenant, l.AllocationID))
		if err != nil {
			return nil, err
		}
		if a.ProjectID != d.ProjectID || a.EquipmentID != l.EquipmentID || a.Status == "released" {
			return nil, conflict("Die Reservierung zu diesem Case wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		quantity := l.Quantity
		disposition := ""
		location := l.FromLocationID
		action := rental.Checkout
		available := before.QuantityAvailable
		blocked := before.QuantityBlocked
		class := "available"
		delta := -quantity
		if c.Action == "checkout" {
			reservedSource, e := caseSourcePrepared(ctx, tx, tenant, l.EquipmentID, location)
			if e != nil {
				return nil, e
			}
			if dispatchLocationBalance(before, location) < reservedSource {
				return nil, conflict("Am Lagerplatz ist weniger Bestand als für die vorbereiteten Cases nötig. Bitte den Bestand prüfen.")
			}
			if !stockServiceable(before) || available < quantity || dispatchLocationBalance(before, location) < quantity {
				return nil, conflict("Der Inhalt des Cases ist am gewählten Lagerplatz nicht verfügbar. Bitte den Bestand prüfen.")
			}
			if available-before.QuantityHeld < quantity {
				return nil, heldConflict(before)
			}
			if err = checkCleaned(ctx, tx, tenant, l.EquipmentID, available, quantity); err != nil {
				return nil, err
			}
			if verify == nil {
				return nil, conflict("Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.")
			}
			if err = verify(ctx, "project", d.ProjectID); err != nil {
				return nil, err
			}
			if int64(a.Quantity-a.CheckedOut) < quantity {
				return nil, conflict("Für dieses Projekt ist nicht genug reserviert. Bitte die Reservierung erhöhen.")
			}
			a.CheckedOut += int(quantity)
			a.Outstanding += int(quantity)
			if a.StartsAt != nil && a.StartsAt.After(now) {
				a.StartsAt = &now
			}
			if err = checkCapacity(ctx, tx, tenant, a, int(before.QuantityTotal-before.QuantityBlocked-before.QuantityInTransit-before.QuantityHeld), false); err != nil {
				if before.QuantityHeld > 0 {
					return nil, heldConflict(before)
				}
				return nil, err
			}
			available -= quantity
			l.CheckedOut = quantity
			l.Outstanding = quantity
		} else {
			ret := returns[l.EquipmentID]
			quantity = ret.Quantity
			disposition = ret.Disposition
			location = ret.ToLocationID
			action = rental.Checkin
			delta = quantity
			if quantity > l.Outstanding || quantity > int64(a.Outstanding) {
				return nil, conflict("Es kann nicht mehr zurückgenommen werden, als mit diesem Case ausgegeben wurde.")
			}
			if disposition == rental.Damaged {
				blocked += quantity
				class = "blocked"
				a.ReturnedDamaged += int(quantity)
				l.ReturnedDamaged += quantity
			} else {
				if !stockServiceable(before) {
					return nil, conflict("Das Gerät ist nicht aktiv oder nicht einsatzbereit. Bitte die Rückgabe als beschädigt buchen.")
				}
				available += quantity
				a.Returned += int(quantity)
				l.Returned += quantity
			}
			a.Outstanding -= int(quantity)
			l.Outstanding -= quantity
		}
		if err = verifyLocation(ctx, verify, location, c.Action == "checkout"); err != nil {
			return nil, err
		}
		if err = changeLocationBalance(ctx, tx, tenant, l.EquipmentID, location, class, int(delta)); err != nil {
			return nil, err
		}
		prepared := int64(0)
		if _, err = tx.Exec(ctx, `UPDATE case_dispatch_lines SET prepared=$4,outstanding=$5 WHERE tenant_id=$1 AND dispatch_id=$2 AND equipment_id=$3`, tenant, d.ID, l.EquipmentID, prepared, l.Outstanding); err != nil {
			return nil, err
		}
		a.Status = allocationStatus(a)
		if err = saveAllocation(ctx, tx, tenant, a); err != nil {
			return nil, err
		}
		if action == rental.Checkin {
			if err = recordTurnaround(ctx, tx, tenant, child, a, int(quantity), disposition == rental.Damaged, now); err != nil {
				return nil, err
			}
			if err = recordCleaning(ctx, tx, tenant, child, a, int(quantity), disposition == rental.Damaged, now); err != nil {
				return nil, err
			}
		}
		status := before.Status
		if status != "retired" && status != "in_maintenance" {
			status = stockStatus(before.QuantityTotal, available, blocked, before.QuantityTotal-available-blocked-before.QuantityInTransit, before.QuantityInTransit)
		}
		if _, err = tx.Exec(ctx, `UPDATE equipment SET quantity_available=$3,quantity_blocked=$4,status=$5,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, l.EquipmentID, available, blocked, status); err != nil {
			return nil, err
		}
		after, err := stockLocked(ctx, tx, tenant, l.EquipmentID, now)
		if err != nil {
			return nil, err
		}
		result := rental.Result{OperationID: child, Action: action, Allocation: a, QuantityAvailable: int(available), QuantityBlocked: int(blocked), AcceptedAt: now, StockRevision: after.StockRevision}
		if action == rental.Checkout {
			result.FromLocationID = location
		} else {
			result.ToLocationID = location
		}
		cmd := rental.Command{OperationID: child, Action: action, EquipmentID: l.EquipmentID, ProjectID: &d.ProjectID, AllocationID: &l.AllocationID, Quantity: int(quantity), Disposition: disposition, LocationID: location, SourceUnassigned: action == rental.Checkout && location == nil}
		raw, _ := json.Marshal(result)
		if _, err = tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES($1,$2,$3,$4)`, tenant, child, countHash(actor, d.ID, "case-child", cmd), raw); err != nil {
			return nil, err
		}
		audit, _ := json.Marshal(map[string]any{"command": cmd, "result": result, "case_dispatch_id": d.ID, "parent_operation_id": parent})
		if _, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, l.EquipmentID, "rental."+action, actor, audit); err != nil {
			return nil, err
		}
		movements = append(movements, rental.CaseDispatchMovement{EquipmentID: l.EquipmentID, Quantity: quantity, Disposition: disposition, Result: result, Before: before, After: after})
	}
	return movements, nil
}
