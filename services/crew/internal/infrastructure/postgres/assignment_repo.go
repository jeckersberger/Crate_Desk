package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// assignmentColumns lists all columns of the crew_assignments table for consistent scanning.
const assignmentColumns = `
	id, crew_member_id, project_id, tenant_id, role,
	start_date, end_date, hours_planned, hours_actual,
	status, notes, responded_at, responded_by, COALESCE(response_message, ''), created_at,
	COALESCE(project_name, ''), COALESCE(notice, ''), starts_at, ends_at, COALESCE(place, '')`

// AssignmentRepo implements domain.AssignmentRepository using PostgreSQL.
type AssignmentRepo struct {
	pool *pgxpool.Pool
}

// NewAssignmentRepo creates a new AssignmentRepo.
func NewAssignmentRepo(pool *pgxpool.Pool) *AssignmentRepo {
	return &AssignmentRepo{pool: pool}
}

// scanAssignment scans a single crew_assignments row into a domain.CrewAssignment.
func scanAssignment(row pgx.Row) (*domain.CrewAssignment, error) {
	a := &domain.CrewAssignment{}
	var (
		role      *string
		startDate *time.Time
		endDate   *time.Time
		notes     *string
	)

	err := row.Scan(
		&a.ID, &a.CrewMemberID, &a.ProjectID, &a.TenantID, &role,
		&startDate, &endDate, &a.HoursPlanned, &a.HoursActual,
		&a.Status, &notes, &a.RespondedAt, &a.RespondedBy, &a.ResponseMessage, &a.CreatedAt,
		&a.ProjectName, &a.Notice, &a.StartsAt, &a.EndsAt, &a.Place,
	)
	if err != nil {
		return nil, err
	}

	if role != nil {
		a.Role = *role
	}
	if startDate != nil {
		a.StartDate = startDate.Format("2006-01-02")
	}
	if endDate != nil {
		a.EndDate = endDate.Format("2006-01-02")
	}
	if notes != nil {
		a.Notes = *notes
	}

	return a, nil
}

// busySQL liefert alles, was eine Person im Zeitraum $2 bis $3 belegt. Einsätze ohne
// Uhrzeit und Abwesenheiten gelten für ganze Tage.
const busySQL = `SELECT crew_member_id, '` + domain.BusyAssigned + `' AS reason, starts_at IS NOT NULL AS exact FROM crew_assignments
	WHERE tenant_id = $1 AND status <> 'cancelled' AND id <> $4 AND ($5::uuid IS NULL OR project_id <> $5)
		AND COALESCE(starts_at, COALESCE(start_date, end_date)::timestamp AT TIME ZONE 'Europe/Berlin') < $3
		AND COALESCE(ends_at, (COALESCE(end_date, start_date) + 1)::timestamp AT TIME ZONE 'Europe/Berlin') > $2
	UNION ALL SELECT crew_member_id, '` + domain.BusyAbsent + `', TRUE FROM crew_availability_blocks
	WHERE tenant_id = $1 AND start_date::timestamp AT TIME ZONE 'Europe/Berlin' < $3 AND (end_date + 1)::timestamp AT TIME ZONE 'Europe/Berlin' > $2
	UNION ALL SELECT crew_member_id, '` + domain.BusyAbsent + `', TRUE FROM crew_availability
	WHERE tenant_id = $1 AND status = 'unavailable' AND date::timestamp AT TIME ZONE 'Europe/Berlin' < $3 AND (date + 1)::timestamp AT TIME ZONE 'Europe/Berlin' > $2`

// Busy implements domain.AssignmentRepository.
func (r *AssignmentRepo) Busy(ctx context.Context, tenantID uuid.UUID, from, until time.Time, exceptProject *uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT crew_member_id, MAX(reason) FROM (`+busySQL+`) busy GROUP BY crew_member_id`, tenantID, from, until, uuid.Nil, exceptProject)
	if err != nil {
		return nil, fmt.Errorf("assignment_repo: busy: %w", err)
	}
	busy, id, reason := map[uuid.UUID]string{}, uuid.Nil, ""
	if _, err := pgx.ForEachRow(rows, []any{&id, &reason}, func() error { busy[id] = reason; return nil }); err != nil {
		return nil, fmt.Errorf("assignment_repo: busy: %w", err)
	}
	return busy, nil
}

// reserve sperrt die Person bis zum Ende der Transaktion und prüft, ob sie frei ist.
// Ist nur ein ganzer Tag im Spiel, darf allowOverlap trotzdem einteilen.
func reserve(ctx context.Context, tx pgx.Tx, a *domain.CrewAssignment, allowOverlap bool) error {
	if a.StartsAt == nil && (allowOverlap || a.StartDate+a.EndDate == "" || a.Status == domain.AssignmentStatusCancelled) {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM crew_members WHERE id = $1 AND tenant_id = $2 FOR NO KEY UPDATE`, a.CrewMemberID, a.TenantID); err != nil {
		return fmt.Errorf("assignment_repo: lock member: %w", err)
	}
	from, until := a.StartsAt, a.EndsAt
	if from == nil {
		if err := tx.QueryRow(ctx, `SELECT COALESCE($1::date, $2::date)::timestamp AT TIME ZONE 'Europe/Berlin', (COALESCE($2::date, $1::date) + 1)::timestamp AT TIME ZONE 'Europe/Berlin'`,
			nilIfEmpty(a.StartDate), nilIfEmpty(a.EndDate)).Scan(&from, &until); err != nil {
			return fmt.Errorf("assignment_repo: days: %w", err)
		}
	}
	var busy, exact bool
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) > 0, COALESCE(BOOL_OR(exact), FALSE) FROM (`+busySQL+`) busy WHERE crew_member_id = $6`, a.TenantID, from, until, a.ID, nil, a.CrewMemberID).Scan(&busy, &exact); err != nil {
		return fmt.Errorf("assignment_repo: free: %w", err)
	}
	switch {
	case !busy || allowOverlap && !exact:
		return nil
	case a.StartsAt != nil && exact:
		return domain.ErrMemberBusy
	default:
		return domain.ErrMemberBusyDay
	}
}

// Create inserts a new crew assignment record.
func (r *AssignmentRepo) Create(ctx context.Context, assignment *domain.CrewAssignment, allowOverlap bool) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := reserve(ctx, tx, assignment, allowOverlap); err != nil {
			return err
		}
		return insertAssignment(ctx, tx, assignment)
	})
}

func insertAssignment(ctx context.Context, tx pgx.Tx, assignment *domain.CrewAssignment) error {
	query := `
		INSERT INTO crew_assignments (
			id, crew_member_id, project_id, tenant_id, role,
			start_date, end_date, hours_planned, hours_actual,
			status, notes, project_name, notice, notice_at, starts_at, ends_at, place
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::text,
			CASE WHEN $13::text IS NOT NULL THEN clock_timestamp() END, $14, $15, $16)
		ON CONFLICT (id) DO NOTHING
		RETURNING created_at`

	err := tx.QueryRow(ctx, query,
		assignment.ID, assignment.CrewMemberID, assignment.ProjectID, assignment.TenantID,
		nilIfEmpty(assignment.Role),
		nilIfEmpty(assignment.StartDate), nilIfEmpty(assignment.EndDate),
		assignment.HoursPlanned, assignment.HoursActual,
		assignment.Status, nilIfEmpty(assignment.Notes), nilIfEmpty(assignment.ProjectName), nilIfEmpty(assignment.Notice),
		assignment.StartsAt, assignment.EndsAt, nilIfEmpty(assignment.Place),
	).Scan(&assignment.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return repeated(ctx, tx, assignment)
	}
	if err != nil {
		return fmt.Errorf("assignment_repo: create: %w", err)
	}
	return nil
}

// repeated übernimmt den schon gespeicherten Einsatz, wenn dieselbe Person im selben
// Projekt gemeint ist.
func repeated(ctx context.Context, tx pgx.Tx, assignment *domain.CrewAssignment) error {
	known, err := scanAssignment(tx.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM crew_assignments WHERE id = $1 AND tenant_id = $2`, assignmentColumns), assignment.ID, assignment.TenantID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("assignment_repo: repeated: %w", err)
	}
	if err != nil || known.CrewMemberID != assignment.CrewMemberID || known.ProjectID != assignment.ProjectID || known.Status == domain.AssignmentStatusCancelled {
		return domain.ErrAssignmentTransition
	}
	*assignment = *known
	return nil
}

// Move implements domain.AssignmentRepository.
func (r *AssignmentRepo) Move(ctx context.Context, tenantID, id uuid.UUID, apply func(*domain.CrewAssignment) error) (*domain.CrewAssignment, error) {
	var assignment *domain.CrewAssignment
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) (err error) {
		assignment, err = scanAssignment(tx.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM crew_assignments WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, assignmentColumns), id, tenantID))
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrAssignmentNotFound
		}
		if err != nil {
			return fmt.Errorf("assignment_repo: lock: %w", err)
		}
		if err := apply(assignment); err != nil {
			return err
		}
		if err := reserve(ctx, tx, assignment, false); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE crew_assignments SET starts_at = $3, ends_at = $4, place = $5, start_date = $6, end_date = $7, status = $8,
				responded_at = $9, responded_by = $10, response_message = NULLIF($11, ''), notice = $12::text, notice_at = CASE WHEN $12::text IS NOT NULL THEN clock_timestamp() END
			WHERE id = $1 AND tenant_id = $2`, id, tenantID, assignment.StartsAt, assignment.EndsAt, nilIfEmpty(assignment.Place), assignment.StartDate, assignment.EndDate, assignment.Status,
			assignment.RespondedAt, assignment.RespondedBy, assignment.ResponseMessage, nilIfEmpty(assignment.Notice)); err != nil {
			return fmt.Errorf("assignment_repo: move: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return assignment, nil
}

// GetByID returns one tenant-scoped assignment.
func (r *AssignmentRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.CrewAssignment, error) {
	query := fmt.Sprintf(`SELECT %s FROM crew_assignments WHERE id = $1 AND tenant_id = $2`, assignmentColumns)
	assignment, err := scanAssignment(r.pool.QueryRow(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrAssignmentNotFound
		}
		return nil, fmt.Errorf("assignment_repo: get_by_id: %w", err)
	}
	return assignment, nil
}

// Modify implements domain.AssignmentRepository. Die Buchungsanfrage wird zuerst gesperrt,
// in derselben Reihenfolge wie bei einer Antwort über den Link.
func (r *AssignmentRepo) Modify(ctx context.Context, tenantID, id uuid.UUID, apply func(*domain.CrewAssignment) (string, error)) (*domain.CrewAssignment, error) {
	var assignment *domain.CrewAssignment
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var bookingID *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM crew_booking_requests WHERE assignment_id = $1 AND tenant_id = $2 AND status = 'pending' FOR UPDATE`, id, tenantID).Scan(&bookingID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("assignment_repo: lock booking: %w", err)
		}
		assignment, err = scanAssignment(tx.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM crew_assignments WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, assignmentColumns), id, tenantID))
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrAssignmentNotFound
		}
		if err != nil {
			return fmt.Errorf("assignment_repo: lock: %w", err)
		}
		before := assignment.Status
		bookingStatus, err := apply(assignment)
		if err != nil {
			return err
		}
		if before == domain.AssignmentStatusCancelled && assignment.Status != before && assignment.StartsAt != nil {
			if err := reserve(ctx, tx, assignment, false); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE crew_assignments SET status = $3, responded_at = $4, responded_by = $5, response_message = NULLIF($6, ''),
			notice = $7::text, notice_at = CASE WHEN $7::text IS NOT NULL THEN clock_timestamp() END
			WHERE id = $1 AND tenant_id = $2`, id, tenantID, assignment.Status, assignment.RespondedAt, assignment.RespondedBy, assignment.ResponseMessage, nilIfEmpty(assignment.Notice)); err != nil {
			return fmt.Errorf("assignment_repo: modify: %w", err)
		}
		if bookingID == nil || bookingStatus == "" {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE crew_booking_requests SET status = $3, response_message = NULLIF($4, ''), responded_at = NOW()
			WHERE id = $1 AND tenant_id = $2`, *bookingID, tenantID, bookingStatus, assignment.ResponseMessage); err != nil {
			return fmt.Errorf("assignment_repo: close booking: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return assignment, nil
}

// ListByMember returns all assignments for a specific crew member within a tenant.
func (r *AssignmentRepo) ListByMember(ctx context.Context, crewMemberID uuid.UUID, tenantID uuid.UUID) ([]*domain.CrewAssignment, error) {
	return r.ListAll(ctx, tenantID, domain.AssignmentFilter{MemberID: &crewMemberID})
}

// ListAll returns the assignments of a tenant. Ein Einsatz ohne Enddatum gilt nur für seinen
// Starttag; Einsätze ohne Datum erscheinen nur, wenn kein Zeitraum gewählt ist.
func (r *AssignmentRepo) ListAll(ctx context.Context, tenantID uuid.UUID, filter domain.AssignmentFilter) ([]*domain.CrewAssignment, error) {
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`SELECT %s FROM crew_assignments WHERE tenant_id = $1
		AND ($2::uuid IS NULL OR project_id = $2) AND ($3::uuid IS NULL OR crew_member_id = $3)
		AND ($4::date IS NULL OR COALESCE(end_date, start_date) >= $4) AND ($5::date IS NULL OR COALESCE(start_date, end_date) <= $5)
		ORDER BY start_date DESC NULLS LAST, created_at DESC`, assignmentColumns),
		tenantID, filter.ProjectID, filter.MemberID, nilIfEmpty(filter.From), nilIfEmpty(filter.To))
	if err != nil {
		return nil, fmt.Errorf("assignment_repo: list: %w", err)
	}
	defer rows.Close()
	items := make([]*domain.CrewAssignment, 0)
	for rows.Next() {
		item, err := scanAssignment(rows)
		if err != nil {
			return nil, fmt.Errorf("assignment_repo: list scan: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// Ensure interface compliance at compile time.
var _ domain.AssignmentRepository = (*AssignmentRepo)(nil)
