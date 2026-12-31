package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// turnaroundPlan is everything beyond the allocations that keeps equipment from
// being promised: the configured buffer after each booking and actual returns
// that are still being prepared.
type turnaroundPlan struct {
	buffer time.Duration
	active []domain.AvailabilityTurnaround
	// consumable material does not come back after the booking.
	consumable bool
	// loan limits a device of a partner company to its own period; loanStock is
	// what could be promised of it.
	loan      *domain.EquipmentLoan
	loanStock int64
}

// equipmentBuffer reads the turnaround time of the equipment's own category and
// falls back to the category of its type.
func equipmentBuffer(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID) (time.Duration, error) {
	var hours int
	err := tx.QueryRow(ctx, `SELECT COALESCE(own.buffer_hours, inherited.buffer_hours, 0) FROM equipment e
		LEFT JOIN categories own ON own.tenant_id=e.tenant_id AND own.id=e.category_id
		LEFT JOIN equipment_types t ON t.tenant_id=e.tenant_id AND t.id=e.equipment_type_id
		LEFT JOIN categories inherited ON inherited.tenant_id=e.tenant_id AND inherited.id=t.category_id
		WHERE e.tenant_id=$1 AND e.id=$2`, tenant, equipment).Scan(&hours)
	return time.Duration(hours) * time.Hour, err
}

// recordTurnaround freezes when returned material becomes rentable again.
func recordTurnaround(ctx context.Context, tx pgx.Tx, tenant, operation uuid.UUID, a rental.Allocation, quantity int, damaged bool, at time.Time) error {
	buffer, err := equipmentBuffer(ctx, tx, tenant, a.EquipmentID)
	if err != nil || buffer <= 0 || quantity <= 0 {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rental_turnarounds(tenant_id,operation_id,allocation_id,equipment_id,quantity,damaged,returned_at,available_from) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		tenant, operation, a.ID, a.EquipmentID, quantity, damaged, at, rental.AfterBuffer(at, buffer))
	return err
}

// loadTurnaroundPlan runs under the caller's transaction. Damaged returns are
// already missing from capacity while they are blocked, so they only count once a
// repair released them before their turnaround time was over.
func loadTurnaroundPlan(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID, now time.Time) (turnaroundPlan, error) {
	plan := turnaroundPlan{active: []domain.AvailabilityTurnaround{}}
	buffer, err := equipmentBuffer(ctx, tx, tenant, equipment)
	if err != nil {
		return plan, err
	}
	plan.buffer = buffer
	if plan.consumable, err = isConsumable(ctx, tx, tenant, equipment); err != nil {
		return plan, err
	}
	if plan.consumable {
		plan.buffer = 0
	}
	var total, blocked, transit int64
	var loan loanColumns
	if err = tx.QueryRow(ctx, `SELECT COALESCE(quantity_total,0),quantity_blocked,quantity_in_transit,loan_id,loan_partner,loan_from,loan_until,loan_barcode,loan_rfid,loan_serial FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, equipment).
		Scan(&total, &blocked, &transit, &loan.id, &loan.partner, &loan.from, &loan.until, &loan.barcode, &loan.rfid, &loan.serial); err != nil {
		return plan, err
	}
	if plan.loan = loan.value(); plan.loan != nil {
		held, err := loadHeldStock(ctx, tx, tenant, equipment, total, blocked)
		if err != nil {
			return plan, err
		}
		plan.loanStock = total - blocked - transit - held.quantity
	}
	rows, err := tx.Query(ctx, `SELECT quantity,damaged,returned_at,available_from FROM rental_turnarounds WHERE tenant_id=$1 AND equipment_id=$2 AND available_from>$3 ORDER BY available_from,operation_id,allocation_id`, tenant, equipment, now)
	if err != nil {
		return plan, err
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.AvailabilityTurnaround
		var damaged bool
		if err = rows.Scan(&item.Quantity, &damaged, &item.ReturnedAt, &item.AvailableFrom); err != nil {
			return plan, err
		}
		if damaged {
			held := min(blocked, item.Quantity)
			blocked -= held
			item.Quantity -= held
		}
		if item.Quantity > 0 {
			plan.active = append(plan.active, item)
		}
	}
	return plan, rows.Err()
}

// commitments combines planned bookings and actual returns into one time line.
func (p turnaroundPlan) commitments(allocations []rental.Allocation, now time.Time) []stockCommitment {
	result := make([]stockCommitment, 0, len(allocations)+len(p.active))
	for _, a := range allocations {
		result = append(result, p.commitment(a, now))
	}
	for _, item := range p.active {
		start, end := item.ReturnedAt.UTC(), item.AvailableFrom.UTC()
		result = append(result, stockCommitment{quantity: item.Quantity, start: &start, end: &end})
	}
	if p.loan != nil {
		result = append(result, p.outsideLoan(allocations)...)
	}
	return result
}

// outsideLoan takes a borrowed device out of the plan before and after its loan.
// Units that are still out at the end already keep it from being promised.
func (p turnaroundPlan) outsideLoan(allocations []rental.Allocation) []stockCommitment {
	spare := p.loanStock
	for _, a := range allocations {
		spare -= int64(a.Outstanding)
	}
	if spare <= 0 {
		return nil
	}
	from, until := p.loan.From.UTC(), p.loan.Until.UTC()
	return []stockCommitment{{quantity: spare, end: &from}, {quantity: spare, start: &until}}
}

// loanConflict explains a refused period of a borrowed device.
func (p turnaroundPlan) loanConflict(window stockCommitment) error {
	if p.loan == nil || (window.start != nil && !window.start.Before(p.loan.From) && window.end != nil && !window.end.After(p.loan.Until)) {
		return nil
	}
	return conflict("Dieses Leihgerät von " + p.loan.Partner + " steht Ihnen nur zur Verfügung: " + rental.FormatPeriod(p.loan.From, p.loan.Until) + ". Bitte zuerst die Leihe verlängern.")
}

// commitment extends a booking by the buffer. A booking that ended without ever
// being handed out needs no preparation afterwards.
func (p turnaroundPlan) commitment(a rental.Allocation, now time.Time) stockCommitment {
	c := effectiveCommitment(a, now)
	if p.consumable && c.end != nil && c.end.After(now) {
		c.end = nil
	}
	if p.buffer > 0 && c.end != nil && (a.Outstanding > 0 || c.end.After(now)) {
		end := rental.AfterBuffer(*c.end, p.buffer)
		c.end = &end
	}
	return c
}

func (p turnaroundPlan) applies() bool { return p.buffer > 0 || len(p.active) > 0 }
