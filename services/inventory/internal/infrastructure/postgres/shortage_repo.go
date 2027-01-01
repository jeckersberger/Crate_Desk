package postgres

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ListShortages compares confirmed bookings plus open demand with the stock that
// can actually be rented. All rows are read from one snapshot.
func (r *AvailabilityRepo) ListShortages(ctx context.Context, tenant uuid.UUID, from, to time.Time) ([]domain.EquipmentShortage, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if !validAvailabilityWindow(from, to) {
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
	open, err := openDemand(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	candidates, err := bookedEquipment(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	for id := range open {
		candidates[id] = true
	}
	ids := make([]uuid.UUID, 0, len(candidates))
	for id := range candidates {
		ids = append(ids, id)
	}
	facts, err := loadStockFacts(ctx, tx, tenant, ids, now, false)
	if err != nil {
		return nil, err
	}
	result := []domain.EquipmentShortage{}
	for _, id := range ids {
		detail, err := facts.availability(id, from, to, now)
		if err != nil {
			return nil, err
		}
		if shortage := equipmentShortage(detail, open[id]); shortage != nil {
			result = append(result, *shortage)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].From.Equal(result[j].From) {
			return result[i].From.Before(result[j].From)
		}
		if result[i].EquipmentName != result[j].EquipmentName {
			return result[i].EquipmentName < result[j].EquipmentName
		}
		return result[i].EquipmentID.String() < result[j].EquipmentID.String()
	})
	return result, tx.Commit(ctx)
}

func openDemand(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (map[uuid.UUID][]rental.Requirement, error) {
	rows, err := tx.Query(ctx, `SELECT `+requirementColumns+` FROM rental_requirements WHERE tenant_id=$1 AND status='pending' ORDER BY id`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[uuid.UUID][]rental.Requirement{}
	for rows.Next() {
		item, err := scanRequirement(rows)
		if err != nil {
			return nil, err
		}
		result[item.EquipmentID] = append(result[item.EquipmentID], item)
	}
	return result, rows.Err()
}

func bookedEquipment(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT equipment_id FROM rental_allocations WHERE tenant_id=$1 AND status<>'released' AND quantity>returned+returned_damaged`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		result[id] = true
	}
	return result, rows.Err()
}

// equipmentShortage puts open demand on top of the confirmed time line. The
// reported range spans the first to the last moment with missing stock.
func equipmentShortage(detail *domain.EquipmentAvailability, open []rental.Requirement) *domain.EquipmentShortage {
	buffer := time.Duration(detail.BufferHours) * time.Hour
	commitments := make([]stockCommitment, 0, len(detail.Intervals)+len(open))
	for _, i := range detail.Intervals {
		start, end := i.From, i.To
		commitments = append(commitments, stockCommitment{quantity: i.Reserved, start: &start, end: &end})
	}
	pending := make([]stockCommitment, 0, len(open))
	for _, item := range open {
		start, end := item.StartsAt.UTC(), rental.AfterBuffer(item.EndsAt, buffer)
		pending = append(pending, stockCommitment{allocation: rental.Allocation{ProjectID: item.ProjectID}, quantity: int64(item.Quantity), start: &start, end: &end})
	}
	var result *domain.EquipmentShortage
	for _, i := range availabilityIntervals(append(commitments, pending...), detail.From, detail.To, detail.Capacity) {
		missing := i.Reserved - detail.Capacity
		if missing <= 0 {
			continue
		}
		if result == nil {
			result = &domain.EquipmentShortage{EquipmentID: detail.EquipmentID, EquipmentName: detail.EquipmentName, Capacity: detail.Capacity, From: i.From}
			if detail.Loan != nil {
				result.LoanPartner = detail.Loan.Partner
			}
		}
		result.To = i.To
		if missing > result.Missing {
			result.Missing, result.Required = missing, i.Reserved
		}
	}
	if result != nil {
		result.Projects = shortageProjects(detail.Bookings, pending, result.From, result.To)
	}
	return result
}

func shortageProjects(bookings []domain.AvailabilityBooking, pending []stockCommitment, from, to time.Time) []domain.ShortageProject {
	byProject := map[uuid.UUID]*domain.ShortageProject{}
	project := func(id uuid.UUID) *domain.ShortageProject {
		if byProject[id] == nil {
			byProject[id] = &domain.ShortageProject{ProjectID: id}
		}
		return byProject[id]
	}
	for _, b := range bookings {
		if commitmentOverlaps(stockCommitment{quantity: b.Quantity, start: b.EffectiveStart, end: b.EffectiveEnd}, &from, &to) {
			project(b.ProjectID).Confirmed += b.Quantity
		}
	}
	for _, c := range pending {
		if commitmentOverlaps(c, &from, &to) {
			project(c.allocation.ProjectID).Open += c.quantity
		}
	}
	result := make([]domain.ShortageProject, 0, len(byProject))
	for _, item := range byProject {
		result = append(result, *item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ProjectID.String() < result[j].ProjectID.String() })
	return result
}
