package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

// openMaterial is what can still move: demand and bookings that are neither
// cancelled, released nor completely returned.
const openMaterial = `status<>'released' AND quantity>returned+returned_damaged`

// errPeriodConflict rolls the transaction back while the answer lists why.
var errPeriodConflict = errors.New("period conflict")

// ExecutePeriod moves a project's material to new times in one transaction.
func (r *RentalRepo) ExecutePeriod(ctx context.Context, tenant, actor uuid.UUID, c rental.PeriodCommand, verify RentalVerifier) (*rental.PeriodResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if err := validatePeriod(c); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	result := rental.PeriodResult{OperationID: c.OperationID, ProjectID: c.ProjectID, Requirements: []rental.Requirement{}, Conflicts: []rental.PeriodConflict{}}
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOtherOperation(ctx, tx, tenant, c.OperationID); err != nil {
			return err
		}
		var savedHash string
		var saved []byte
		err := tx.QueryRow(ctx, `SELECT command_hash,result FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, c.OperationID).Scan(&savedHash, &saved)
		if err == nil {
			if savedHash != hash {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			return json.Unmarshal(saved, &result)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		gate, err := lockProjectGate(ctx, tx, tenant, c.ProjectID)
		if err != nil {
			return err
		}
		if gate != "open" {
			return conflict("Das Projekt ist abgeschlossen. Bitte zuerst das Projekt wieder öffnen.")
		}
		if verify == nil {
			return conflict("Das Projekt konnte nicht geprüft werden. Bitte später erneut versuchen.")
		}
		// The gate above decides whether the project is open. The project service
		// itself is asking here and may be reopening it in the same step.
		if err := verify(ctx, "project_exists", c.ProjectID); err != nil {
			return err
		}
		shift, err := loadPeriodShift(ctx, tx, tenant, c)
		if err != nil {
			return err
		}
		result.Kept = shift.kept
		equipment := make([]uuid.UUID, 0, len(shift.allocations))
		for id := range shift.allocations {
			equipment = append(equipment, id)
		}
		sort.Slice(equipment, func(i, j int) bool { return equipment[i].String() < equipment[j].String() })
		now := time.Now().UTC()
		for _, id := range equipment {
			found, err := shift.apply(ctx, tx, tenant, c.ProjectID, id, now)
			if err != nil {
				return err
			}
			if found != nil {
				result.Conflicts = append(result.Conflicts, *found)
			}
			result.Moved += len(shift.allocations[id])
		}
		if len(result.Conflicts) > 0 {
			return errPeriodConflict
		}
		moved, pending, err := saveShiftedRequirements(ctx, tx, tenant, shift.requirements)
		if err != nil {
			return err
		}
		result.Requirements, result.Accepted = moved, true
		result.Moved += pending
		result.AcceptedAt = now
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rental_operations(tenant_id,operation_id,command_hash,result) VALUES ($1,$2,$3,$4)`, tenant, c.OperationID, hash, payload); err != nil {
			return err
		}
		audit, err := json.Marshal(struct {
			Command rental.PeriodCommand `json:"command"`
			Result  rental.PeriodResult  `json:"result"`
			ActorID uuid.UUID            `json:"actor_id"`
		}{c, result, actor})
		if err != nil {
			return err
		}
		for _, id := range equipment {
			if _, err := tx.Exec(ctx, `INSERT INTO equipment_history(id,tenant_id,equipment_id,action,user_id,details) VALUES ($1,$2,$3,'rental.period',$4,$5)`, uuid.New(), tenant, id, actor, audit); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO rental_outbox(id,tenant_id,operation_id,event_type,payload) VALUES ($1,$2,$3,'rental.period',$4)`, uuid.New(), tenant, c.OperationID, audit)
		return err
	})
	if errors.Is(err, errPeriodConflict) {
		result.Moved, result.AcceptedAt = 0, time.Now().UTC()
		return &result, nil
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func validatePeriod(c rental.PeriodCommand) error {
	if c.OperationID == uuid.Nil || c.ProjectID == uuid.Nil || len(c.Moves) == 0 || len(c.Moves) > 2 {
		return badCommand("Die Anfrage ist unvollständig oder ungültig. Bitte neu laden und erneut versuchen.")
	}
	for _, move := range c.Moves {
		if move.StartsAt.IsZero() || !move.EndsAt.After(move.StartsAt) {
			return badCommand("Das Ende muss nach dem Beginn liegen.")
		}
	}
	return nil
}

// periodShift collects the new times before anything is written.
type periodShift struct {
	allocations  map[uuid.UUID][]rental.Allocation // by equipment, with the new times
	requirements []rental.Requirement              // with the new times
	kept         int
}

func sameBound(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

func matchingMove(moves []rental.PeriodMove, from, until *time.Time) *rental.PeriodMove {
	for i := range moves {
		if sameBound(moves[i].From, from) && sameBound(moves[i].Until, until) {
			return &moves[i]
		}
	}
	return nil
}

// loadPeriodShift runs behind the project gate, which every new booking of the
// project needs, so the selection cannot grow before the rows are locked.
func loadPeriodShift(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, c rental.PeriodCommand) (*periodShift, error) {
	shift := &periodShift{allocations: map[uuid.UUID][]rental.Allocation{}}
	rows, err := tx.Query(ctx, `SELECT `+requirementColumns+` FROM rental_requirements r WHERE tenant_id=$1 AND project_id=$2 AND status<>'cancelled'
		AND NOT EXISTS (SELECT 1 FROM rental_allocations a WHERE a.tenant_id=r.tenant_id AND a.id=r.allocation_id AND a.quantity<=a.returned+a.returned_damaged) ORDER BY id`, tenant, c.ProjectID)
	if err != nil {
		return nil, err
	}
	requirements, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rental.Requirement, error) { return scanRequirement(row) })
	if err != nil {
		return nil, err
	}
	target := map[uuid.UUID]*rental.PeriodMove{}
	planned := map[uuid.UUID]bool{}
	for _, item := range requirements {
		planned[item.ID] = true
		move := matchingMove(c.Moves, &item.StartsAt, &item.EndsAt)
		if move == nil {
			shift.keep(c.Moves, &item.StartsAt, &item.EndsAt)
			continue
		}
		target[item.ID] = move
		if !item.StartsAt.Equal(move.StartsAt) || !item.EndsAt.Equal(move.EndsAt) {
			item.StartsAt, item.EndsAt = move.StartsAt.UTC(), move.EndsAt.UTC()
			shift.requirements = append(shift.requirements, item)
		}
	}
	rows, err = tx.Query(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2 AND `+openMaterial+` ORDER BY id`, tenant, c.ProjectID)
	if err != nil {
		return nil, err
	}
	allocations, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rental.Allocation, error) { return scanAllocation(row) })
	if err != nil {
		return nil, err
	}
	for _, a := range allocations {
		var move *rental.PeriodMove
		if a.RequirementID != nil && planned[*a.RequirementID] {
			if move = target[*a.RequirementID]; move == nil {
				continue // already counted with its requirement
			}
		} else if move = matchingMove(c.Moves, a.StartsAt, a.EndsAt); move == nil {
			move = earlyIssueMove(c.Moves, a)
		}
		if move == nil {
			shift.keep(c.Moves, a.StartsAt, a.EndsAt)
			continue
		}
		start, end := move.StartsAt.UTC(), move.EndsAt.UTC()
		// Material that already left keeps the moment it left.
		if a.CheckedOut > 0 && a.StartsAt != nil && !sameBound(a.StartsAt, move.From) && a.StartsAt.Before(end) {
			start = *a.StartsAt
		}
		if sameBound(a.StartsAt, &start) && sameBound(a.EndsAt, &end) {
			continue
		}
		a.StartsAt, a.EndsAt = &start, &end
		shift.allocations[a.EquipmentID] = append(shift.allocations[a.EquipmentID], a)
	}
	return shift, nil
}

// earlyIssueMove recognizes manually assigned material that was handed out
// before the planned start and therefore starts earlier than the project.
func earlyIssueMove(moves []rental.PeriodMove, a rental.Allocation) *rental.PeriodMove {
	for i := range moves {
		if a.CheckedOut > 0 && a.StartsAt != nil && moves[i].From != nil && a.StartsAt.Before(*moves[i].From) && sameBound(a.EndsAt, moves[i].Until) {
			return &moves[i]
		}
	}
	return nil
}

// keep counts material with a period of its own; what is already at the new
// times (a repeated change) is not worth mentioning.
func (s *periodShift) keep(moves []rental.PeriodMove, from, until *time.Time) {
	for _, move := range moves {
		if sameBound(from, &move.StartsAt) && sameBound(until, &move.EndsAt) {
			return
		}
	}
	s.kept++
}

// apply locks one device, compares its time line before and after the change and
// writes the new times. Only stock that the change itself claims can conflict, so
// shortening a project always works, even when the device is overbooked already.
func (s *periodShift) apply(ctx context.Context, tx pgx.Tx, tenant, project, equipment uuid.UUID, now time.Time) (*rental.PeriodConflict, error) {
	var total, blocked, transit int64
	var name string
	if err := tx.QueryRow(ctx, `SELECT name,quantity_total,quantity_blocked,quantity_in_transit FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, equipment).Scan(&name, &total, &blocked, &transit); err != nil {
		return nil, err
	}
	held, err := loadHeldStock(ctx, tx, tenant, equipment, total, blocked)
	if err != nil {
		return nil, err
	}
	plan, err := loadTurnaroundPlan(ctx, tx, tenant, equipment, now)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT `+allocationColumns+` FROM rental_allocations WHERE tenant_id=$1 AND equipment_id=$2 AND `+openMaterial+` ORDER BY starts_at NULLS FIRST,id`, tenant, equipment)
	if err != nil {
		return nil, err
	}
	before, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rental.Allocation, error) { return scanAllocation(row) })
	if err != nil {
		return nil, err
	}
	moved := map[uuid.UUID]rental.Allocation{}
	for _, a := range s.allocations[equipment] {
		moved[a.ID] = a
	}
	after := make([]rental.Allocation, len(before))
	for i, a := range before {
		after[i] = a
		// Only the times change; quantities may have moved on before the lock.
		if next, ok := moved[a.ID]; ok {
			after[i].StartsAt, after[i].EndsAt = next.StartsAt, next.EndsAt
		}
	}
	found := newShortfall(plan.commitments(before, now), plan.commitments(after, now), total-blocked-transit-held.quantity)
	if found == nil {
		for _, a := range after {
			if _, ok := moved[a.ID]; ok {
				if _, err := tx.Exec(ctx, `UPDATE rental_allocations SET starts_at=$3,ends_at=$4 WHERE tenant_id=$1 AND id=$2`, tenant, a.ID, a.StartsAt, a.EndsAt); err != nil {
					return nil, err
				}
			}
		}
		return nil, nil
	}
	found.EquipmentID, found.EquipmentName, found.BufferHours = equipment, name, int(plan.buffer/time.Hour)
	if plan.loan != nil {
		found.LoanPartner, found.LoanFrom, found.LoanUntil = plan.loan.Partner, &plan.loan.From, &plan.loan.Until
	}
	for _, a := range before {
		c := plan.commitment(a, now)
		if a.ProjectID != project && commitmentOverlaps(c, found.From, found.Until) {
			found.Bookings = append(found.Bookings, rental.PeriodBooking{ProjectID: a.ProjectID, StartsAt: a.StartsAt, EndsAt: a.EndsAt, Quantity: c.quantity, Overdue: c.overdue})
		}
	}
	return found, nil
}

// newShortfall returns the span in which the change needs more than there is and
// more than before.
func newShortfall(before, after []stockCommitment, capacity int64) *rental.PeriodConflict {
	points := []time.Time{}
	for _, list := range [][]stockCommitment{before, after} {
		for _, c := range list {
			for _, at := range []*time.Time{c.start, c.end} {
				if at != nil {
					points = append(points, *at)
				}
			}
		}
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Before(points[j]) })
	var result *rental.PeriodConflict
	for i := 0; i <= len(points); i++ {
		var from, until *time.Time
		if i > 0 {
			from = &points[i-1]
		}
		if i < len(points) {
			until = &points[i]
		}
		if from != nil && until != nil && !until.After(*from) {
			continue
		}
		needed := reservedDuring(after, from, until)
		if needed <= capacity || needed <= reservedDuring(before, from, until) {
			continue
		}
		if result == nil {
			result = &rental.PeriodConflict{From: from, Bookings: []rental.PeriodBooking{}}
		}
		result.Until = until
		result.Missing = max(result.Missing, needed-capacity)
	}
	return result
}

func reservedDuring(commitments []stockCommitment, from, until *time.Time) int64 {
	var sum int64
	for _, c := range commitments {
		if commitmentOverlaps(c, from, until) {
			sum += c.quantity
		}
	}
	return sum
}

func saveShiftedRequirements(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, requirements []rental.Requirement) ([]rental.Requirement, int, error) {
	moved, pending := []rental.Requirement{}, 0
	for _, item := range requirements {
		saved, err := scanRequirement(tx.QueryRow(ctx, `UPDATE rental_requirements SET starts_at=$3,ends_at=$4,revision=revision+1 WHERE tenant_id=$1 AND id=$2 RETURNING `+requirementColumns, tenant, item.ID, item.StartsAt, item.EndsAt))
		if err != nil {
			return nil, 0, err
		}
		if saved.Status == rental.RequirementPending {
			pending++
		}
		moved = append(moved, saved)
	}
	return moved, pending, nil
}

// LateReturn is material of another project that is overdue and needed here.
func (r *RentalRepo) LateReturns(ctx context.Context, tenant, project uuid.UUID) ([]rental.LateReturn, error) {
	if tenant == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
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
	rows, err := tx.Query(ctx, `SELECT b.equipment_id, MIN(COALESCE(b.starts_at,$3)), MAX(b.ends_at) FROM rental_allocations b
		WHERE b.tenant_id=$1 AND b.project_id=$2 AND b.status<>'released' AND b.quantity>b.checked_out AND (b.ends_at IS NULL OR b.ends_at>$3)
			AND EXISTS (SELECT 1 FROM rental_allocations a WHERE a.tenant_id=b.tenant_id AND a.equipment_id=b.equipment_id AND a.project_id<>b.project_id
				AND a.checked_out>a.returned+a.returned_damaged AND a.ends_at<=$3)
		GROUP BY b.equipment_id ORDER BY b.equipment_id`, tenant, project, now)
	if err != nil {
		return nil, err
	}
	type need struct {
		equipment uuid.UUID
		from      time.Time
		until     *time.Time
	}
	needs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (n need, err error) {
		err = row.Scan(&n.equipment, &n.from, &n.until)
		return
	})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(needs))
	for _, n := range needs {
		ids = append(ids, n.equipment)
	}
	facts, err := loadStockFacts(ctx, tx, tenant, ids, now, false)
	if err != nil {
		return nil, err
	}
	result := []rental.LateReturn{}
	for _, n := range needs {
		from := n.from
		if from.Before(now) {
			from = now
		}
		until := from.AddDate(0, 0, 1)
		if n.until != nil {
			until = *n.until
		}
		detail, err := facts.availability(n.equipment, from, until, now)
		if err != nil {
			return nil, err
		}
		if detail.Reserved <= detail.Capacity {
			continue // enough other pieces
		}
		for _, booking := range detail.Bookings {
			if booking.Overdue && booking.ProjectID != project {
				result = append(result, rental.LateReturn{EquipmentID: n.equipment, EquipmentName: detail.EquipmentName, ProjectID: booking.ProjectID, Quantity: booking.QuantityOutstanding, DueAt: *booking.EndsAt, NeededAt: n.from})
			}
		}
	}
	return result, tx.Commit(ctx)
}
