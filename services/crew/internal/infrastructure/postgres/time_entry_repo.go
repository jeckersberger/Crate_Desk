package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// timeEntrySelect liest Zeiteinträge samt Namen der Person.
const timeEntrySelect = `SELECT
	e.id, e.tenant_id, e.crew_member_id, concat_ws(' ', m.first_name, m.last_name), e.assignment_id, e.project_id,
	COALESCE(e.activity, ''), e.check_in_time, e.check_out_time, e.duration_minutes, e.break_minutes,
	e.break_seconds, e.break_started_at, COALESCE(e.notes, ''), e.status, e.created_at, e.updated_at
	FROM time_entries e JOIN crew_members m ON m.id = e.crew_member_id AND m.tenant_id = e.tenant_id `

// TimeEntryRepo implements domain.TimeEntryRepository using PostgreSQL.
type TimeEntryRepo struct{ pool *pgxpool.Pool }

// NewTimeEntryRepo creates a new TimeEntryRepo.
func NewTimeEntryRepo(pool *pgxpool.Pool) *TimeEntryRepo { return &TimeEntryRepo{pool: pool} }

func scanTimeEntry(row pgx.Row) (*domain.TimeEntry, error) {
	e := &domain.TimeEntry{}
	err := row.Scan(&e.ID, &e.TenantID, &e.CrewMemberID, &e.CrewMemberName, &e.AssignmentID, &e.ProjectID,
		&e.Activity, &e.CheckInTime, &e.CheckOutTime, &e.DurationMinutes, &e.BreakMinutes,
		&e.BreakSeconds, &e.BreakStartedAt, &e.Notes, &e.Status, &e.CreatedAt, &e.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrTimeEntryNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("time_entry_repo: scan: %w", err)
	}
	return e, nil
}

// lockMember reiht alle Änderungen einer Person hintereinander, damit die Prüfung auf
// Überschneidungen auch bei gleichzeitigen Anfragen gilt.
func lockMember(ctx context.Context, tx pgx.Tx, tenantID, memberID uuid.UUID) error {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM crew_members WHERE id = $1 AND tenant_id = $2 FOR NO KEY UPDATE`, memberID, tenantID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrCrewMemberNotFound
	}
	return err
}

func checkOverlap(ctx context.Context, tx pgx.Tx, e *domain.TimeEntry) error {
	var overlaps bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM time_entries WHERE tenant_id = $1 AND crew_member_id = $2 AND id <> $3 AND status <> 'cancelled'
			AND check_in_time < COALESCE($5::timestamptz, 'infinity') AND COALESCE(check_out_time, 'infinity') > $4)`,
		e.TenantID, e.CrewMemberID, e.ID, e.CheckInTime, e.CheckOutTime).Scan(&overlaps)
	if err == nil && overlaps {
		return domain.ErrTimeOverlap
	}
	return err
}

func timeEntryError(action string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "idx_time_entries_one_active" {
		return domain.ErrAlreadyCheckedIn
	}
	return fmt.Errorf("time_entry_repo: %s: %w", action, err)
}

func logTimeEntry(ctx context.Context, tx pgx.Tx, e *domain.TimeEntry, old *domain.TimeEntryValues, change domain.TimeEntryChange) error {
	var before []byte
	if old != nil {
		data, err := json.Marshal(old)
		if err != nil {
			return err
		}
		before = data
	}
	after, err := json.Marshal(e.Values())
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO time_entry_events (tenant_id, time_entry_id, action, reason, old_values, new_values, actor_id, actor_email)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, e.TenantID, e.ID, change.Action, change.Reason, before, after, change.Actor.ID, change.Actor.Email)
	return err
}

// Add implements domain.TimeEntryRepository.
func (r *TimeEntryRepo) Add(ctx context.Context, e *domain.TimeEntry, change domain.TimeEntryChange) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockMember(ctx, tx, e.TenantID, e.CrewMemberID); err != nil {
			return err
		}
		if e.Status == domain.TimeEntryStatusActive {
			var running bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_entries WHERE tenant_id = $1 AND crew_member_id = $2 AND status = 'active')`,
				e.TenantID, e.CrewMemberID).Scan(&running); err != nil {
				return err
			}
			if running {
				return domain.ErrAlreadyCheckedIn
			}
		}
		if err := checkOverlap(ctx, tx, e); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO time_entries (id, tenant_id, crew_member_id, assignment_id, project_id, activity,
				check_in_time, check_out_time, duration_minutes, break_minutes, break_seconds, notes, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING created_at, updated_at`,
			e.ID, e.TenantID, e.CrewMemberID, e.AssignmentID, e.ProjectID, nilIfEmpty(e.Activity),
			e.CheckInTime, e.CheckOutTime, e.DurationMinutes, e.BreakMinutes, e.BreakSeconds, nilIfEmpty(e.Notes), e.Status,
		).Scan(&e.CreatedAt, &e.UpdatedAt)
		if err != nil {
			return timeEntryError("add", err)
		}
		return logTimeEntry(ctx, tx, e, nil, change)
	})
}

// widened gilt, wenn der neue Zeitraum über den bisherigen hinausreicht.
func widened(old *domain.TimeEntryValues, e *domain.TimeEntry) bool {
	if e.CheckInTime.Before(old.CheckInTime) {
		return true
	}
	return old.CheckOutTime != nil && (e.CheckOutTime == nil || e.CheckOutTime.After(*old.CheckOutTime))
}

// Modify implements domain.TimeEntryRepository.
func (r *TimeEntryRepo) Modify(ctx context.Context, tenantID, id uuid.UUID, change domain.TimeEntryChange, apply func(*domain.TimeEntry) error) (*domain.TimeEntry, error) {
	var entry *domain.TimeEntry
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		found, err := scanTimeEntry(tx.QueryRow(ctx, timeEntrySelect+`WHERE e.id = $1 AND e.tenant_id = $2`, id, tenantID))
		if err != nil {
			return err
		}
		// Erst die Person sperren, dann neu lesen: dieselbe Reihenfolge wie beim Anlegen.
		if err := lockMember(ctx, tx, tenantID, found.CrewMemberID); err != nil {
			return err
		}
		if entry, err = scanTimeEntry(tx.QueryRow(ctx, timeEntrySelect+`WHERE e.id = $1 AND e.tenant_id = $2 FOR UPDATE OF e`, id, tenantID)); err != nil {
			return err
		}
		old := entry.Values()
		if err := apply(entry); err != nil {
			return err
		}
		if entry.Status != domain.TimeEntryStatusCancelled && widened(old, entry) {
			if err := checkOverlap(ctx, tx, entry); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `UPDATE time_entries SET assignment_id = $3, project_id = $4, activity = $5, check_in_time = $6, check_out_time = $7,
				duration_minutes = $8, break_minutes = $9, break_seconds = $10, break_started_at = $11, notes = $12, status = $13, updated_at = NOW()
			WHERE id = $1 AND tenant_id = $2 RETURNING updated_at`,
			id, tenantID, entry.AssignmentID, entry.ProjectID, nilIfEmpty(entry.Activity), entry.CheckInTime, entry.CheckOutTime,
			entry.DurationMinutes, entry.BreakMinutes, entry.BreakSeconds, entry.BreakStartedAt, nilIfEmpty(entry.Notes), entry.Status,
		).Scan(&entry.UpdatedAt); err != nil {
			return timeEntryError("modify", err)
		}
		return logTimeEntry(ctx, tx, entry, old, change)
	})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

// GetByID implements domain.TimeEntryRepository.
func (r *TimeEntryRepo) GetByID(ctx context.Context, tenantID, id uuid.UUID) (*domain.TimeEntry, error) {
	return scanTimeEntry(r.pool.QueryRow(ctx, timeEntrySelect+`WHERE e.id = $1 AND e.tenant_id = $2`, id, tenantID))
}

// GetActiveByMember liefert die laufende Zeiterfassung oder nil.
func (r *TimeEntryRepo) GetActiveByMember(ctx context.Context, crewMemberID, tenantID uuid.UUID) (*domain.TimeEntry, error) {
	e, err := scanTimeEntry(r.pool.QueryRow(ctx, timeEntrySelect+`WHERE e.crew_member_id = $1 AND e.tenant_id = $2 AND e.status = 'active'`, crewMemberID, tenantID))
	if errors.Is(err, domain.ErrTimeEntryNotFound) {
		return nil, nil
	}
	return e, err
}

// List implements domain.TimeEntryRepository.
func (r *TimeEntryRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.TimeEntryFilter) ([]*domain.TimeEntry, error) {
	rows, err := r.pool.Query(ctx, timeEntrySelect+`WHERE e.tenant_id = $1
		AND ($2::uuid IS NULL OR e.crew_member_id = $2) AND ($3::uuid IS NULL OR e.project_id = $3)
		AND ($4::timestamptz IS NULL OR e.check_in_time >= $4) AND ($5::timestamptz IS NULL OR e.check_in_time < $5)
		ORDER BY e.check_in_time DESC, e.id`, tenantID, filter.MemberID, filter.ProjectID, filter.From, filter.To)
	if err != nil {
		return nil, fmt.Errorf("time_entry_repo: list: %w", err)
	}
	defer rows.Close()
	items := make([]*domain.TimeEntry, 0)
	for rows.Next() {
		item, err := scanTimeEntry(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListEvents implements domain.TimeEntryRepository.
func (r *TimeEntryRepo) ListEvents(ctx context.Context, tenantID, id uuid.UUID) ([]*domain.TimeEntryEvent, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, action, reason, old_values, new_values, actor_id, actor_email, created_at
		FROM time_entry_events WHERE tenant_id = $1 AND time_entry_id = $2 ORDER BY id DESC`, tenantID, id)
	if err != nil {
		return nil, fmt.Errorf("time_entry_repo: list events: %w", err)
	}
	defer rows.Close()
	events := make([]*domain.TimeEntryEvent, 0)
	for rows.Next() {
		event := &domain.TimeEntryEvent{}
		if err := rows.Scan(&event.ID, &event.Action, &event.Reason, &event.Old, &event.New, &event.ActorID, &event.ActorEmail, &event.CreatedAt); err != nil {
			return nil, fmt.Errorf("time_entry_repo: scan event: %w", err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

var _ domain.TimeEntryRepository = (*TimeEntryRepo)(nil)
