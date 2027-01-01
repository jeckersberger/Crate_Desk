package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// stockFacts holds everything the stock and availability rules need to know
// about a selection of equipment. It is read with a fixed number of queries, so
// one device and the whole warehouse follow the same rules without asking the
// database once per device.
type stockFacts struct {
	rows        map[uuid.UUID]stockRow
	allocations map[uuid.UUID][]rental.Allocation
	// prepared is packed or loaded into a case but not handed out yet.
	prepared    map[uuid.UUID]int64
	transit     map[uuid.UUID]int64
	locations   map[uuid.UUID][]rental.LocationStock
	holds       map[uuid.UUID][]domain.EquipmentHold
	turnarounds map[uuid.UUID][]turnaroundRow
}

// stockRow is the equipment itself with the turnaround time of its category.
type stockRow struct {
	name              string
	revision          int64
	total, available  int64
	blocked, transit  int64
	condition, status string
	active, missing   bool
	consumable        bool
	buffer            time.Duration
	loan              loanColumns
}

type turnaroundRow struct {
	domain.AvailabilityTurnaround
	damaged bool
}

// loadStockFacts reads the facts behind stockFacts.snapshot and stockFacts.plan.
// Ids the tenant does not own are missing from rows. With lock the equipment is
// locked first, so that the remaining facts cannot change any more.
func loadStockFacts(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID, now time.Time, lock bool) (*stockFacts, error) {
	f, err := loadPlanFacts(ctx, tx, tenant, ids, now, lock)
	if err != nil {
		return nil, err
	}
	f.allocations = map[uuid.UUID][]rental.Allocation{}
	f.prepared, f.transit = map[uuid.UUID]int64{}, map[uuid.UUID]int64{}
	f.locations = map[uuid.UUID][]rental.LocationStock{}
	// Finished bookings no longer count anywhere and would only pile up.
	rows, err := tx.Query(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=ANY($2)
		AND (checked_out<>returned+returned_damaged OR (status<>'released' AND quantity>returned+returned_damaged)) ORDER BY id`, tenant, ids)
	if err != nil {
		return nil, err
	}
	var a rental.Allocation
	if err = eachRow(rows, func() (err error) {
		if a, err = scanAllocation(rows); err == nil {
			f.allocations[a.EquipmentID] = append(f.allocations[a.EquipmentID], a)
		}
		return err
	}); err != nil {
		return nil, err
	}
	if err = sumByEquipment(ctx, tx, f.prepared, `SELECT p.equipment_id,COALESCE(SUM(GREATEST(p.quantity_packed-a.checked_out,0)),0)::bigint FROM rental_packing_items p JOIN rental_allocations a ON a.id=p.allocation_id AND a.tenant_id=p.tenant_id
		WHERE p.tenant_id=$1 AND p.equipment_id=ANY($2) AND p.status='active' AND a.status<>'released' GROUP BY p.equipment_id`, tenant, ids); err != nil {
		return nil, err
	}
	if err = sumByEquipment(ctx, tx, f.prepared, `SELECT equipment_id,SUM(prepared)::bigint FROM case_dispatch_lines WHERE tenant_id=$1 AND equipment_id=ANY($2) AND prepared>0 GROUP BY equipment_id`, tenant, ids); err != nil {
		return nil, err
	}
	if err = sumByEquipment(ctx, tx, f.transit, `SELECT equipment_id,SUM(quantity_in_transit)::bigint FROM stock_transfer_lines WHERE tenant_id=$1 AND equipment_id=ANY($2) AND quantity_in_transit>0 GROUP BY equipment_id`, tenant, ids); err != nil {
		return nil, err
	}
	if rows, err = tx.Query(ctx, `SELECT equipment_id,location_id,quantity_available,quantity_blocked FROM equipment_location_stock WHERE tenant_id=$1 AND equipment_id=ANY($2) AND (quantity_available>0 OR quantity_blocked>0) ORDER BY equipment_id,location_id`, tenant, ids); err != nil {
		return nil, err
	}
	return f, eachRow(rows, func() error {
		var id uuid.UUID
		var b rental.LocationStock
		if err := rows.Scan(&id, &b.LocationID, &b.QuantityAvailable, &b.QuantityBlocked); err != nil {
			return err
		}
		f.locations[id] = append(f.locations[id], b)
		return nil
	})
}

// loadPlanFacts reads only what stockFacts.plan needs.
func loadPlanFacts(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ids []uuid.UUID, now time.Time, lock bool) (*stockFacts, error) {
	f := &stockFacts{rows: map[uuid.UUID]stockRow{}, turnarounds: map[uuid.UUID][]turnaroundRow{}}
	query := `SELECT e.id,e.name,e.stock_revision,COALESCE(e.quantity_total,0),COALESCE(e.quantity_available,0),e.quantity_blocked,e.quantity_in_transit,COALESCE(e.condition,''),COALESCE(e.status,''),COALESCE(e.is_active,false),
		e.quantity_total IS NULL OR e.quantity_available IS NULL OR e.condition IS NULL OR e.status IS NULL,
		e.kind='` + domain.KindConsumable + `',COALESCE(own.buffer_hours,inherited.buffer_hours,0),
		e.loan_id,e.loan_partner,e.loan_from,e.loan_until,e.loan_barcode,e.loan_rfid,e.loan_serial
		FROM equipment e
		LEFT JOIN categories own ON own.tenant_id=e.tenant_id AND own.id=e.category_id
		LEFT JOIN equipment_types t ON t.tenant_id=e.tenant_id AND t.id=e.equipment_type_id
		LEFT JOIN categories inherited ON inherited.tenant_id=e.tenant_id AND inherited.id=t.category_id
		WHERE e.tenant_id=$1 AND e.id=ANY($2)`
	if lock {
		query += " ORDER BY e.id FOR UPDATE OF e"
	}
	rows, err := tx.Query(ctx, query, tenant, ids)
	if err != nil {
		return nil, err
	}
	if err = eachRow(rows, func() error {
		var id uuid.UUID
		var r stockRow
		var hours int
		if err := rows.Scan(&id, &r.name, &r.revision, &r.total, &r.available, &r.blocked, &r.transit, &r.condition, &r.status, &r.active, &r.missing, &r.consumable, &hours,
			&r.loan.id, &r.loan.partner, &r.loan.from, &r.loan.until, &r.loan.barcode, &r.loan.rfid, &r.loan.serial); err != nil {
			return err
		}
		r.buffer = time.Duration(hours) * time.Hour
		f.rows[id] = r
		return nil
	}); err != nil {
		return nil, err
	}
	if f.holds, err = activeHolds(ctx, tx, tenant, ids...); err != nil {
		return nil, err
	}
	if rows, err = tx.Query(ctx, `SELECT equipment_id,quantity,damaged,returned_at,available_from FROM rental_turnarounds WHERE tenant_id=$1 AND equipment_id=ANY($2) AND available_from>$3 ORDER BY available_from,operation_id,allocation_id`, tenant, ids, now); err != nil {
		return nil, err
	}
	return f, eachRow(rows, func() error {
		var id uuid.UUID
		var item turnaroundRow
		if err := rows.Scan(&id, &item.Quantity, &item.damaged, &item.ReturnedAt, &item.AvailableFrom); err != nil {
			return err
		}
		f.turnarounds[id] = append(f.turnarounds[id], item)
		return nil
	})
}

func eachRow(rows pgx.Rows, read func() error) error {
	defer rows.Close()
	for rows.Next() {
		if err := read(); err != nil {
			return err
		}
	}
	return rows.Err()
}

func sumByEquipment(ctx context.Context, tx pgx.Tx, into map[uuid.UUID]int64, query string, args ...any) error {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	return eachRow(rows, func() error {
		var id uuid.UUID
		var quantity int64
		if err := rows.Scan(&id, &quantity); err != nil {
			return err
		}
		into[id] += quantity
		return nil
	})
}

func (f *stockFacts) held(id uuid.UUID) heldStock {
	r := f.rows[id]
	return heldStock{domain.HeldQuantity(f.holds[id], r.total, r.blocked), f.holds[id]}
}
