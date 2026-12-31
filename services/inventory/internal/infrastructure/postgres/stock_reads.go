package postgres

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"sort"
	"time"
)

func stockStatus(total, available, blocked, outstanding int64, transit ...int64) string {
	if available > 0 || total == 0 {
		return "available"
	}
	if blocked == total {
		return "damaged"
	}
	if outstanding > 0 {
		return "checked_out"
	}
	if len(transit) > 0 && transit[0] > 0 {
		return "in_transit"
	}
	return "damaged"
}
func stockServiceable(s rental.StockSnapshot) bool {
	return s.IsActive && s.Status != "retired" && s.Status != "in_maintenance" && (s.Condition == "operational" || s.Condition == "good" || s.Condition == "fair")
}

// All equipment mutation paths acquire this same row. No project/packing gate is
// acquired after it, preserving the existing gate-before-equipment lock order.
func stockLocked(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID, now time.Time) (rental.StockSnapshot, error) {
	return stockSnapshot(ctx, tx, tenant, equipment, now, true)
}
func stockSnapshot(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID, now time.Time, lock bool) (rental.StockSnapshot, error) {
	s := rental.StockSnapshot{EquipmentID: equipment, Conflicts: []rental.StockConflict{}}
	var missing bool
	query := `SELECT stock_revision,COALESCE(quantity_total,0),COALESCE(quantity_available,0),quantity_blocked,quantity_in_transit,COALESCE(condition,''),COALESCE(status,''),COALESCE(is_active,false),quantity_total IS NULL OR quantity_available IS NULL OR condition IS NULL OR status IS NULL FROM equipment WHERE tenant_id=$1 AND id=$2`
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRow(ctx, query, tenant, equipment).Scan(&s.StockRevision, &s.QuantityTotal, &s.QuantityAvailable, &s.QuantityBlocked, &s.QuantityInTransit, &s.Condition, &s.Status, &s.IsActive, &missing)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, apperrors.ErrNotFound
	}
	if err != nil {
		return s, err
	}
	rows, err := tx.Query(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 ORDER BY id`, tenant, equipment)
	if err != nil {
		return s, err
	}
	allocations := []rental.Allocation{}
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			rows.Close()
			return s, err
		}
		s.QuantityOutstanding += int64(a.Outstanding)
		allocations = append(allocations, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return s, err
	}
	err = tx.QueryRow(ctx, `SELECT COALESCE(SUM(GREATEST(p.quantity_packed-a.checked_out,0)),0)::bigint FROM rental_packing_items p JOIN rental_allocations a ON a.id=p.allocation_id AND a.tenant_id=p.tenant_id WHERE p.tenant_id=$1 AND p.equipment_id=$2 AND p.status='active' AND a.status<>'released'`, tenant, equipment).Scan(&s.PreparedRemaining)
	if err != nil {
		return s, err
	}
	var ledgerTransit int64
	casePrepared, caseErr := casePreparedStock(ctx, tx, tenant, equipment)
	if caseErr != nil {
		return s, caseErr
	}
	s.PreparedRemaining += casePrepared
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(quantity_in_transit),0) FROM stock_transfer_lines WHERE tenant_id=$1 AND equipment_id=$2`, tenant, equipment).Scan(&ledgerTransit); err != nil {
		return s, err
	}
	s.ReconciliationRequired = missing || ledgerTransit != s.QuantityInTransit || s.QuantityInTransit < 0 || (s.Condition != "operational" && s.Condition != "good" && s.Condition != "fair" && s.Condition != "damaged" && s.Condition != "decommissioned") || s.QuantityTotal < 0 || s.QuantityAvailable < 0 || s.QuantityBlocked < 0 || s.QuantityOutstanding < 0 || s.QuantityTotal != s.QuantityAvailable+s.QuantityBlocked+s.QuantityOutstanding+s.QuantityInTransit
	if s.Status != "in_maintenance" && s.Status != "retired" && s.Status != stockStatus(s.QuantityTotal, s.QuantityAvailable, s.QuantityBlocked, s.QuantityOutstanding, s.QuantityInTransit) {
		s.ReconciliationRequired = true
	}
	if (s.Condition == "damaged" || s.Condition == "decommissioned") && s.QuantityAvailable > 0 {
		s.ReconciliationRequired = true
	}
	if err := loadLocationBalances(ctx, tx, tenant, &s); err != nil {
		return s, err
	}
	if s.UnassignedAvailable < 0 || s.UnassignedBlocked < 0 {
		s.ReconciliationRequired = true
	}
	held, err := loadHeldStock(ctx, tx, tenant, equipment, s.QuantityTotal, s.QuantityBlocked)
	if err != nil {
		return s, err
	}
	held.apply(&s)
	capacity := s.QuantityTotal - s.QuantityBlocked - s.QuantityInTransit - s.QuantityHeld
	if !stockServiceable(s) || capacity < 0 {
		capacity = 0
	}
	consumable, err := isConsumable(ctx, tx, tenant, equipment)
	if err != nil {
		return s, err
	}
	peak := stockCommittedPeak(allocations, now, consumable)
	if peak > capacity {
		s.Conflicts = append(s.Conflicts, rental.StockConflict{Code: "COMMITTED_STOCK_SHORTAGE", Message: "Bestätigte Materialzusagen überschreiten den einsatzfähigen Bestand; Zusagen prüfen.", Required: peak, Available: capacity})
	}
	available := s.QuantityAvailable - s.QuantityHeld
	if !stockServiceable(s) || available < 0 {
		available = 0
	}
	if s.PreparedRemaining > available {
		s.Conflicts = append(s.Conflicts, rental.StockConflict{Code: "PREPARED_STOCK_SHORTAGE", Message: "Vorbereitetes Material überschreitet den einsatzfähigen Lagerbestand; Packlisten prüfen.", Required: s.PreparedRemaining, Available: available})
	}
	return s, nil
}

// Match checkCapacity's interval/overdue rules, clipped to now: completed past
// bookings must not produce a present or future stocktake conflict.
func stockCommittedPeak(allocations []rental.Allocation, now time.Time, consumable bool) int64 {
	type edge struct {
		at    time.Time
		delta int64
	}
	events := []edge{}
	var current, peak int64
	for _, a := range allocations {
		q := int64(a.Quantity) - int64(a.Returned) - int64(a.ReturnedDamaged)
		if a.Status == "released" || q <= 0 {
			continue
		}
		start, end := a.StartsAt, a.EndsAt
		if a.Outstanding > 0 {
			if start != nil && start.After(now) {
				start = &now
			}
			if end != nil && !end.After(now) {
				end = nil
			}
		}
		if end != nil && !end.After(now) {
			continue
		}
		if consumable {
			end = nil
		}
		if start == nil || !start.After(now) {
			current += q
		} else {
			events = append(events, edge{*start, q})
		}
		if end != nil {
			events = append(events, edge{*end, -q})
		}
	}
	peak = current
	sort.Slice(events, func(i, j int) bool {
		return events[i].at.Before(events[j].at) || (events[i].at.Equal(events[j].at) && events[i].delta < events[j].delta)
	})
	for _, e := range events {
		current += e.delta
		if current > peak {
			peak = current
		}
	}
	return peak
}
func (r *RentalRepo) Stock(ctx context.Context, tenant, equipment uuid.UUID) (*rental.StockSnapshot, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	var result rental.StockSnapshot
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		result, err = stockLocked(ctx, tx, tenant, equipment, time.Now().UTC())
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}
func (r *RentalRepo) StockHistory(ctx context.Context, tenant, equipment uuid.UUID) ([]rental.StockHistoryEntry, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	var found bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND id=$2)`, tenant, equipment).Scan(&found); err != nil {
		return nil, err
	}
	if !found {
		return nil, apperrors.ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT details FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND (action IN ('stock.reconcile_stock','stock.release_repaired','stock.count_completed','stock.transfer_dispatched','stock.transfer_received','stock.transfer_returned','stock.transfer_loss') OR (action IN ('rental.checkout','rental.checkin') AND details ? 'stock_result')) ORDER BY created_at DESC,id DESC LIMIT 50`, tenant, equipment)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []rental.StockHistoryEntry{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		entry, err := decodeStockHistory(raw)
		if err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}
