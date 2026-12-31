package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"sort"
	"time"
)

type AvailabilityRepo struct{ pool *pgxpool.Pool }

func NewAvailabilityRepo(pool *pgxpool.Pool) *AvailabilityRepo { return &AvailabilityRepo{pool: pool} }
func validAvailabilityWindow(from, to time.Time) bool {
	return !from.IsZero() && to.After(from) && rental.BillingDays(from, to, rental.BillingCalendar) <= domain.AvailabilityMaxDays
}
func (r *AvailabilityRepo) GetEquipmentAvailability(ctx context.Context, tenant, id uuid.UUID, from, to time.Time) (*domain.EquipmentAvailability, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if id == uuid.Nil || !validAvailabilityWindow(from, to) {
		return nil, badCommand("Bitte ein Gerät und einen gültigen Zeitraum von höchstens 366 Tagen wählen.")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var now time.Time
	if err = tx.QueryRow(ctx, `SELECT transaction_timestamp()`).Scan(&now); err != nil {
		return nil, err
	}
	result, err := equipmentAvailability(ctx, tx, tenant, id, from, to, now)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}
func equipmentAvailability(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, from, to, now time.Time) (*domain.EquipmentAvailability, error) {
	stock, err := stockSnapshot(ctx, tx, tenant, id, now, false)
	if err != nil {
		return nil, err
	}
	result := &domain.EquipmentAvailability{EquipmentID: id, From: from, To: to, AsOf: now, StockRevision: stock.StockRevision, TotalQty: stock.QuantityTotal, Blocked: stock.QuantityBlocked, InTransit: stock.QuantityInTransit, Held: stock.QuantityHeld, Holds: stock.Holds, PreparedRemaining: stock.PreparedRemaining, QuantityOutstanding: stock.QuantityOutstanding, IsActive: stock.IsActive, Condition: stock.Condition, Status: stock.Status, ReconciliationRequired: stock.ReconciliationRequired, Provenance: domain.AvailabilityProvenance, Bookings: []domain.AvailabilityBooking{}}
	if err = tx.QueryRow(ctx, `SELECT name FROM equipment WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&result.EquipmentName); err != nil {
		return nil, err
	}
	pool := stock.QuantityTotal - stock.QuantityBlocked - stock.QuantityInTransit - stock.QuantityHeld
	if pool < 0 {
		pool = 0
	}
	if stock.Status == "in_maintenance" {
		result.InMaintenance = pool
	}
	if stockServiceable(stock) && !stock.ReconciliationRequired {
		result.Capacity = pool
	}
	rows, err := tx.Query(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND status<>'released' AND quantity>returned+returned_damaged ORDER BY id`, tenant, id)
	if err != nil {
		return nil, err
	}
	allocations := []rental.Allocation{}
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		allocations = append(allocations, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	plan, err := loadTurnaroundPlan(ctx, tx, tenant, id, now)
	if err != nil {
		return nil, err
	}
	result.BufferHours = int(plan.buffer / time.Hour)
	result.Turnarounds = plan.active
	result.Loan = plan.loan
	for _, a := range allocations {
		c := plan.commitment(a, now)
		if !commitmentOverlaps(c, &from, &to) {
			continue
		}
		result.Bookings = append(result.Bookings, domain.AvailabilityBooking{AllocationID: a.ID, ProjectID: a.ProjectID, EquipmentID: id, Status: a.Status, Quantity: c.quantity, QuantityOutstanding: int64(a.Outstanding), StartsAt: a.StartsAt, EndsAt: a.EndsAt, EffectiveStart: c.start, EffectiveEnd: c.end, Overdue: c.overdue, SourceKind: a.SourceKind})
	}
	result.Intervals = availabilityIntervals(plan.commitments(allocations, now), from, to, result.Capacity)
	result.Available = result.Capacity
	for _, interval := range result.Intervals {
		if interval.Reserved > result.Reserved {
			result.Reserved = interval.Reserved
		}
		if interval.Available < result.Available {
			result.Available = interval.Available
		}
	}
	return result, nil
}
func (r *AvailabilityRepo) GetTypeAvailability(ctx context.Context, tenant uuid.UUID, filter domain.AvailabilityFilter) ([]domain.TypeAvailabilitySummary, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if !validAvailabilityWindow(filter.From, filter.To) || (filter.CategoryID != nil && *filter.CategoryID == uuid.Nil) {
		return nil, badCommand("Bitte einen gültigen Zeitraum von höchstens 366 Tagen wählen.")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var now time.Time
	if err = tx.QueryRow(ctx, `SELECT transaction_timestamp()`).Scan(&now); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT e.id,e.equipment_type_id,COALESCE(t.name,e.name||COALESCE(' (Leihgerät von '||e.loan_partner||')','')) FROM equipment e LEFT JOIN equipment_types t ON t.tenant_id=e.tenant_id AND t.id=e.equipment_type_id WHERE e.tenant_id=$1 AND (e.loan_id IS NULL OR e.is_active) AND ($2::uuid IS NULL OR e.category_id=$2 OR t.category_id=$2) ORDER BY e.id`, tenant, filter.CategoryID)
	if err != nil {
		return nil, err
	}
	type equipmentLabel struct {
		id     uuid.UUID
		typeID *uuid.UUID
		name   string
	}
	equipment := []equipmentLabel{}
	for rows.Next() {
		var label equipmentLabel
		if err = rows.Scan(&label.id, &label.typeID, &label.name); err != nil {
			rows.Close()
			return nil, err
		}
		equipment = append(equipment, label)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	type typeGroup struct {
		summary   domain.TypeAvailabilitySummary
		intervals [][]domain.AvailabilityInterval
	}
	groups := map[string]*typeGroup{}
	for _, e := range equipment {
		detail, err := equipmentAvailability(ctx, tx, tenant, e.id, filter.From, filter.To, now)
		if err != nil {
			return nil, err
		}
		typeID := uuid.Nil
		key := "name:" + e.name
		if e.typeID != nil {
			typeID = *e.typeID
			key = typeID.String()
		}
		g := groups[key]
		if g == nil {
			g = &typeGroup{summary: domain.TypeAvailabilitySummary{EquipmentTypeID: typeID, Name: e.name, From: filter.From, To: filter.To, AsOf: now, Provenance: domain.AvailabilityProvenance}}
			groups[key] = g
		}
		s := &g.summary
		s.TotalQuantity += int(detail.TotalQty)
		s.Capacity += detail.Capacity
		s.Blocked += detail.Blocked
		s.Held += detail.Held
		s.InMaintenance += int(detail.InMaintenance)
		s.InTransit += int(detail.InTransit)
		s.PreparedRemaining += detail.PreparedRemaining
		s.QuantityOutstanding += detail.QuantityOutstanding
		g.intervals = append(g.intervals, detail.Intervals)
	}
	result := []domain.TypeAvailabilitySummary{}
	for _, g := range groups {
		// Pool concurrent per-row availability, never sum independent row minima.
		changes := map[time.Time][2]int64{}
		for _, intervals := range g.intervals {
			for _, i := range intervals {
				v := changes[i.From]
				v[0] += i.Available
				v[1] += i.Reserved
				changes[i.From] = v
				v = changes[i.To]
				v[0] -= i.Available
				v[1] -= i.Reserved
				changes[i.To] = v
			}
		}
		times := []time.Time{}
		for at := range changes {
			times = append(times, at)
		}
		sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
		available, reserved := int64(0), int64(0)
		g.summary.Available = int(g.summary.Capacity)
		for _, at := range times {
			available += changes[at][0]
			reserved += changes[at][1]
			if !at.Before(filter.To) {
				break
			}
			if available < int64(g.summary.Available) {
				g.summary.Available = int(available)
			}
			if reserved > int64(g.summary.Reserved) {
				g.summary.Reserved = int(reserved)
			}
		}
		if g.summary.TotalQuantity > 0 {
			g.summary.AvailabilityPct = int(int64(g.summary.Available) * 100 / int64(g.summary.TotalQuantity))
		}
		result = append(result, g.summary)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].EquipmentTypeID.String() < result[j].EquipmentTypeID.String()
		}
		return result[i].Name < result[j].Name
	})
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

// Compatibility for internal callers; HTTP exposes full structured availability.
func (r *AvailabilityRepo) GetEquipmentBookings(ctx context.Context, tenant, id uuid.UUID, from, to time.Time) ([]domain.EquipmentBooking, error) {
	detail, err := r.GetEquipmentAvailability(ctx, tenant, id, from, to)
	if err != nil {
		return nil, err
	}
	result := []domain.EquipmentBooking{}
	for _, b := range detail.Bookings {
		start, end := from, to
		if b.EffectiveStart != nil && b.EffectiveStart.After(start) {
			start = *b.EffectiveStart
		}
		if b.EffectiveEnd != nil && b.EffectiveEnd.Before(end) {
			end = *b.EffectiveEnd
		}
		project := b.ProjectID
		result = append(result, domain.EquipmentBooking{EquipmentID: id, Status: b.Status, StartDate: start, EndDate: end, ProjectID: &project})
	}
	return result, nil
}
