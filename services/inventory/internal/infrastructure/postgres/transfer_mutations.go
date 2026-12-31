package postgres

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

type transferDelta struct{ available, blocked, transit, total int64 }
type transferPlacement struct {
	equipment, location uuid.UUID
	class               string
	quantity            int64
}

// Order lock precedes sorted equipment locks. No allocation/project gates are
// acquired afterwards. The complete batch is validated before physical writes.
func applyTransferStock(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, result *rental.TransferResult, c rental.TransferCommand, verify RentalVerifier) error {
	requested := map[uuid.UUID]rental.TransferReceiptLine{}
	for _, item := range c.Items {
		requested[item.LineID] = item
	}
	affected := []rental.TransferLine{}
	found := 0
	for _, line := range result.Lines {
		if _, ok := requested[line.ID]; ok || c.Action == "dispatch" {
			affected = append(affected, line)
			if ok {
				found++
			}
		}
	}
	if found != len(requested) {
		return conflict("Eine Position gehört nicht zu dieser Umlagerung. Bitte neu laden.")
	}
	revisions := map[uuid.UUID]int64{}
	for _, e := range c.ExpectedStockRevisions {
		revisions[e.EquipmentID] = e.ExpectedRevision
	}
	ids := transferEquipmentIDs(affected)
	if len(ids) != len(revisions) {
		return badCommand("Die Bestandsdaten passen nicht zu den gebuchten Geräten. Bitte neu laden.")
	}
	before := map[uuid.UUID]rental.StockSnapshot{}
	deltas := map[uuid.UUID]transferDelta{}
	for _, id := range ids {
		revision, ok := revisions[id]
		if !ok {
			return badCommand("Die Bestandsdaten eines Geräts fehlen. Bitte neu laden.")
		}
		stock, err := stockLocked(ctx, tx, tenant, id, result.AcceptedAt)
		if err != nil {
			return err
		}
		if stock.StockRevision != revision {
			return conflict("Der Bestand von Gerät " + id.String() + " wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		if stock.ReconciliationRequired {
			return conflict("Der Bestand von Gerät " + id.String() + " ist nicht stimmig. Bitte zuerst den Bestand prüfen und korrigieren.")
		}
		before[id] = stock
	}
	placements := []transferPlacement{}
	sourceDebits := map[transferPlacement]int64{}
	for i := range result.Lines {
		line := &result.Lines[i]
		item, ok := requested[line.ID]
		if !ok && c.Action != "dispatch" {
			continue
		}
		delta := deltas[line.EquipmentID]
		if c.Action == "dispatch" {
			if err := verifyLocation(ctx, verify, &line.FromLocationID, true); err != nil {
				return err
			}
			if err := verifyLocation(ctx, verify, &line.ToLocationID, false); err != nil {
				return err
			}
			key := transferPlacement{equipment: line.EquipmentID, location: line.FromLocationID, class: line.StockClass}
			sourceDebits[key] += line.Quantity
			if line.StockClass == "available" {
				prepared, err := caseSourcePrepared(ctx, tx, tenant, line.EquipmentID, &line.FromLocationID)
				if err != nil {
					return err
				}
				if sourceDebits[key] > locationQuantity(before[line.EquipmentID], &line.FromLocationID, "available")-prepared {
					return conflict("Dieser Bestand ist für eine Case-Ausgabe vorbereitet. Bitte anderen Lagerplatz wählen oder die Vorbereitung abbrechen.")
				}
			}
			if sourceDebits[key] > locationQuantity(before[line.EquipmentID], &line.FromLocationID, line.StockClass) {
				return conflict("Am Quell-Lagerplatz ist nicht genug Bestand.")
			}
			placements = append(placements, transferPlacement{line.EquipmentID, line.FromLocationID, line.StockClass, -line.Quantity})
			delta.transit += line.Quantity
			if line.StockClass == "available" {
				delta.available -= line.Quantity
			} else {
				delta.blocked -= line.Quantity
			}
			line.QuantityDispatched = line.Quantity
			line.QuantityInTransit = line.Quantity
		} else if c.Action == "resolve_loss" {
			if *item.Quantity > line.QuantityInTransit {
				return conflict("Der Verlust ist größer als die Menge, die noch unterwegs ist.")
			}
			line.QuantityLost += *item.Quantity
			line.QuantityInTransit -= *item.Quantity
			delta.transit -= *item.Quantity
			delta.total -= *item.Quantity
		} else {
			a, b := *item.QuantityAvailable, *item.QuantityBlocked
			q := a + b
			if q > line.QuantityInTransit {
				return conflict("Die Eingangsmenge ist größer als die Menge, die noch unterwegs ist.")
			}
			if line.StockClass == "blocked" && a > 0 {
				return conflict("Gesperrter Bestand kann nur als gesperrt eingehen. Bitte danach die Reparatur freigeben.")
			}
			destination := line.ToLocationID
			if c.Action == "return_to_source" {
				destination = line.FromLocationID
			}
			if err := verifyLocation(ctx, verify, &destination, false); err != nil {
				return err
			}
			if a > 0 && (before[line.EquipmentID].Condition == "damaged" || before[line.EquipmentID].Condition == "decommissioned") {
				return conflict("Das Gerät ist beschädigt oder stillgelegt. Bitte als gesperrt einbuchen oder zuerst den Zustand ändern.")
			}
			if a > 0 {
				placements = append(placements, transferPlacement{line.EquipmentID, destination, "available", a})
			}
			if b > 0 {
				placements = append(placements, transferPlacement{line.EquipmentID, destination, "blocked", b})
			}
			if c.Action == "return_to_source" {
				line.ReturnedAvailable += a
				line.ReturnedBlocked += b
			} else {
				line.ReceivedAvailable += a
				line.ReceivedBlocked += b
			}
			line.QuantityInTransit -= q
			delta.available += a
			delta.blocked += b
			delta.transit -= q
		}
		deltas[line.EquipmentID] = delta
	}
	for _, id := range ids {
		s, d := before[id], deltas[id]
		a, b, t, total := s.QuantityAvailable+d.available, s.QuantityBlocked+d.blocked, s.QuantityInTransit+d.transit, s.QuantityTotal+d.total
		if a < 0 || b < 0 || t < 0 || total < 0 || a > 2147483647 || b > 2147483647 || t > 2147483647 || total > 2147483647 || a+b+t+s.QuantityOutstanding != total {
			return conflict("Die Umlagerung passt nicht zum aktuellen Bestand. Bitte den Bestand prüfen und korrigieren.")
		}
		if c.Action == "dispatch" && d.available < 0 && a < s.PreparedRemaining {
			return conflict("Ein Teil des Bestands ist bereits für Projekte gepackt. Bitte die Menge verringern oder zuerst auspacken.")
		}
	}
	for _, p := range placements {
		if err := changeLocationBalance(ctx, tx, tenant, p.equipment, &p.location, p.class, int(p.quantity)); err != nil {
			return err
		}
	}
	for _, line := range result.Lines {
		if err := saveTransferLine(ctx, tx, tenant, result.TransferID, line); err != nil {
			return err
		}
	}
	for _, id := range ids {
		s, d := before[id], deltas[id]
		a, b, t, total := s.QuantityAvailable+d.available, s.QuantityBlocked+d.blocked, s.QuantityInTransit+d.transit, s.QuantityTotal+d.total
		status := s.Status
		if status != "retired" && status != "in_maintenance" {
			status = stockStatus(total, a, b, s.QuantityOutstanding, t)
		}
		if _, err := tx.Exec(ctx, `UPDATE equipment SET quantity_available=$3,quantity_blocked=$4,quantity_in_transit=$5,quantity_total=$6,status=$7,stock_revision=stock_revision+1,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, id, a, b, t, total, status); err != nil {
			return err
		}
		after, err := stockLocked(ctx, tx, tenant, id, result.AcceptedAt)
		if err != nil {
			return err
		}
		if after.ReconciliationRequired {
			return conflict("Die Umlagerung würde zu einem unstimmigen Bestand führen. Bitte den Bestand prüfen und korrigieren.")
		}
		result.Changes = append(result.Changes, rental.CountStockChange{EquipmentID: id, Before: s, After: after})
		audit, _ := json.Marshal(struct {
			TransferID uuid.UUID          `json:"transfer_id"`
			Result     rental.StockResult `json:"result"`
		}{result.TransferID, rental.StockResult{OperationID: result.OperationID, Action: transferStockAction(c.Action), ActorID: result.ActorID, AcceptedAt: result.AcceptedAt, Reason: result.Reason, Before: s, After: after}})
		if _, err = tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,$4,$5,$6)`, uuid.New(), tenant, id, "stock."+transferStockAction(c.Action), result.ActorID, audit); err != nil {
			return err
		}
	}
	return nil
}
