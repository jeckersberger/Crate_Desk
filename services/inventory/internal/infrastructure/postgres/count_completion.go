package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

// Count sessions are locked before equipment. Equipment is always locked in
// UUID order; no project, packing or allocation gates are acquired afterwards.
func completeCountStock(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, result *rental.CountResult, verify RentalVerifier) error {
	equipment, err := countEquipment(ctx, tx, tenant, result.CountID)
	if err != nil {
		return err
	}
	lines, err := countLines(ctx, tx, tenant, result.CountID, nil)
	if err != nil {
		return err
	}
	if len(equipment) == 0 || len(lines) != result.Check.LineCount {
		return conflict("Die Inventur ist unvollständig. Bitte neu laden.")
	}
	byEquipment := map[uuid.UUID][]rental.CountLine{}
	for _, line := range lines {
		if line.MeasuredAvailable == nil || line.MeasuredBlocked == nil {
			return conflict("Es sind noch nicht alle Positionen gezählt. Bitte überall Mengen eintragen, auch wenn sie null sind.")
		}
		byEquipment[line.EquipmentID] = append(byEquipment[line.EquipmentID], line)
	}
	type counted struct {
		before                    rental.StockSnapshot
		available, blocked, total int64
		status                    string
	}
	updates := map[uuid.UUID]counted{}
	// Validate the entire batch before writing any stock. The equipment query is
	// ordered, and stockLocked uses the same lock as every physical movement.
	for _, e := range equipment {
		s, err := stockLocked(ctx, tx, tenant, e.EquipmentID, result.AcceptedAt)
		if err != nil {
			return err
		}
		if s.StockRevision != e.Baseline.StockRevision {
			return conflict(fmt.Sprintf("Der Bestand von Gerät %s wurde während der Inventur geändert (Stand %d, jetzt %d). Bitte dieses Gerät neu zählen.", e.EquipmentID, e.Baseline.StockRevision, s.StockRevision))
		}
		if s.StockRevision == 9223372036854775807 || s.ReconciliationRequired {
			return conflict("Der Bestand von Gerät " + e.EquipmentID.String() + " ist nicht stimmig. Bitte zuerst den Bestand prüfen und korrigieren.")
		}
		available, blocked := s.QuantityAvailable, s.QuantityBlocked
		for _, line := range byEquipment[e.EquipmentID] {
			available += *line.MeasuredAvailable - line.ExpectedAvailable
			blocked += *line.MeasuredBlocked - line.ExpectedBlocked
		}
		total := available + blocked + s.QuantityOutstanding + s.QuantityInTransit
		if available < 0 || blocked < 0 || available > 2147483647 || blocked > 2147483647 || total < 0 || total > 2147483647 {
			return conflict("Die gezählten Mengen ergeben keinen gültigen Bestand. Bitte die Zählung prüfen.")
		}
		if available > 0 && (s.Condition == "damaged" || s.Condition == "decommissioned") {
			return conflict("Beschädigte oder stillgelegte Geräte können nicht als verfügbar gezählt werden. Bitte als gesperrt zählen oder den Zustand ändern.")
		}
		status := s.Status
		if status != "retired" && status != "in_maintenance" {
			status = stockStatus(total, available, blocked, s.QuantityOutstanding, s.QuantityInTransit)
		}
		updates[e.EquipmentID] = counted{s, available, blocked, total, status}
	}
	// Existing inactive locations can be counted. An increased class balance is
	// a new placement and must still pass the owning warehouse's active check.
	for _, location := range result.Check.LocationIDs {
		if err := verifyLocation(ctx, verify, location, true); err != nil {
			return err
		}
	}
	activeChecked := map[uuid.UUID]bool{}
	for _, line := range lines {
		if line.LocationID != nil && (*line.MeasuredAvailable > line.ExpectedAvailable || *line.MeasuredBlocked > line.ExpectedBlocked) && !activeChecked[*line.LocationID] {
			if err := verifyLocation(ctx, verify, line.LocationID, false); err != nil {
				return err
			}
			activeChecked[*line.LocationID] = true
		}
	}
	for _, e := range equipment {
		update := updates[e.EquipmentID]
		for _, line := range byEquipment[e.EquipmentID] {
			if line.LocationID == nil {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO equipment_location_stock(tenant_id,equipment_id,location_id,quantity_available,quantity_blocked) VALUES($1,$2,$3,$4,$5) ON CONFLICT(tenant_id,equipment_id,location_id) DO UPDATE SET quantity_available=EXCLUDED.quantity_available,quantity_blocked=EXCLUDED.quantity_blocked`, tenant, e.EquipmentID, line.LocationID, *line.MeasuredAvailable, *line.MeasuredBlocked); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE equipment SET quantity_available=$3,quantity_blocked=$4,quantity_total=$5,status=$6,stock_revision=stock_revision+1,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, e.EquipmentID, update.available, update.blocked, update.total, update.status); err != nil {
			return err
		}
		after, err := stockLocked(ctx, tx, tenant, e.EquipmentID, result.AcceptedAt)
		if err != nil {
			return err
		}
		if after.ReconciliationRequired {
			return conflict("Die Inventur würde zu einem unstimmigen Bestand führen. Bitte die Zählung prüfen.")
		}
		result.Changes = append(result.Changes, rental.CountStockChange{EquipmentID: e.EquipmentID, Before: update.before, After: after})
		audit, _ := json.Marshal(struct {
			CountID uuid.UUID          `json:"count_id"`
			Lines   []rental.CountLine `json:"lines"`
			Result  rental.StockResult `json:"result"`
		}{result.CountID, byEquipment[e.EquipmentID], rental.StockResult{OperationID: result.OperationID, Action: "count_completed", Reason: result.Reason, ActorID: result.ActorID, AcceptedAt: result.AcceptedAt, Before: update.before, After: after}})
		if _, err := tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES($1,$2,$3,'stock.count_completed',$4,$5)`, uuid.New(), tenant, e.EquipmentID, result.ActorID, audit); err != nil {
			return err
		}
	}
	result.Lines = lines
	return nil
}
