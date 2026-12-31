package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

const scheduleColumns = `
	id, tenant_id, equipment_id, name, interval_days,
	last_performed_at, next_due_at, is_active, notes, checklist, created_at, updated_at`

type ScheduleRepo struct {
	pool *pgxpool.Pool
}

func NewScheduleRepo(pool *pgxpool.Pool) *ScheduleRepo {
	return &ScheduleRepo{pool: pool}
}

func scanSchedule(row pgx.Row) (*domain.MaintenanceSchedule, error) {
	s := &domain.MaintenanceSchedule{}
	var nextDue *time.Time
	var notes *string
	if err := row.Scan(
		&s.ID, &s.TenantID, &s.EquipmentID, &s.Name, &s.IntervalDays,
		&s.LastPerformedAt, &nextDue, &s.IsActive, &notes, &s.Checklist, &s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return nil, err
	}
	s.NextDueAt, s.Notes = dateText(nextDue), text(notes)
	return s, nil
}

func (r *ScheduleRepo) Create(ctx context.Context, schedule *domain.MaintenanceSchedule) error {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO maintenance_schedules (
			id, tenant_id, equipment_id, name, interval_days,
			next_due_at, is_active, notes, checklist
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING created_at, updated_at`,
		schedule.ID, schedule.TenantID, schedule.EquipmentID,
		schedule.Name, schedule.IntervalDays,
		nilIfEmpty(schedule.NextDueAt), schedule.IsActive, nilIfEmpty(schedule.Notes), schedule.Checklist,
	).Scan(&schedule.CreatedAt, &schedule.UpdatedAt)
	if err != nil {
		return fmt.Errorf("schedule_repo: create: %w", err)
	}
	return nil
}

func (r *ScheduleRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.MaintenanceSchedule, error) {
	return findSchedule(ctx, r.pool, id, tenantID, "")
}

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func findSchedule(ctx context.Context, db queryer, id, tenantID uuid.UUID, suffix string) (*domain.MaintenanceSchedule, error) {
	query := fmt.Sprintf(`SELECT %s FROM maintenance_schedules WHERE id = $1 AND tenant_id = $2 %s`, scheduleColumns, suffix)
	schedule, err := scanSchedule(db.QueryRow(ctx, query, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrScheduleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("schedule_repo: get_by_id: %w", err)
	}
	return schedule, nil
}

func (r *ScheduleRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.ScheduleFilter) ([]*domain.MaintenanceSchedule, int64, error) {
	where := conditions{}
	where.add("tenant_id = $%d", tenantID)
	if filter.EquipmentID != nil {
		where.add("equipment_id = $%d", *filter.EquipmentID)
	}
	if filter.Active != nil {
		where.add("is_active = $%d", *filter.Active)
	}
	clause := strings.Join(where.clauses, " AND ")

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM maintenance_schedules WHERE `+clause, where.args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("schedule_repo: list count: %w", err)
	}
	limit, offset := pageBounds(filter.Page, filter.PerPage)
	query := fmt.Sprintf(
		`SELECT %s FROM maintenance_schedules WHERE %s ORDER BY next_due_at ASC NULLS LAST, id LIMIT %s OFFSET %s`,
		scheduleColumns, clause, where.next(limit), where.next(offset),
	)
	rows, err := r.pool.Query(ctx, query, where.args...)
	if err != nil {
		return nil, 0, fmt.Errorf("schedule_repo: list query: %w", err)
	}
	items, err := collect(rows, scanSchedule)
	if err != nil {
		return nil, 0, fmt.Errorf("schedule_repo: list: %w", err)
	}
	return items, total, nil
}

func (r *ScheduleRepo) Modify(ctx context.Context, id, tenantID uuid.UUID, change func(*domain.MaintenanceSchedule) error) (*domain.MaintenanceSchedule, error) {
	var schedule *domain.MaintenanceSchedule
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		schedule, err = modifySchedule(ctx, tx, id, tenantID, change)
		return err
	})
	if err != nil {
		return nil, err
	}
	return schedule, nil
}

func modifySchedule(ctx context.Context, tx pgx.Tx, id, tenantID uuid.UUID, change func(*domain.MaintenanceSchedule) error) (*domain.MaintenanceSchedule, error) {
	schedule, err := findSchedule(ctx, tx, id, tenantID, "FOR UPDATE")
	if err != nil {
		return nil, err
	}
	if err := change(schedule); err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `
		UPDATE maintenance_schedules SET
			name = $3, interval_days = $4, next_due_at = $5, last_performed_at = $6,
			is_active = $7, notes = $8, checklist = $9, updated_at = clock_timestamp()
		WHERE id = $1 AND tenant_id = $2
		RETURNING updated_at`,
		id, tenantID, schedule.Name, schedule.IntervalDays, nilIfEmpty(schedule.NextDueAt),
		schedule.LastPerformedAt, schedule.IsActive, nilIfEmpty(schedule.Notes), schedule.Checklist,
	).Scan(&schedule.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("schedule_repo: update: %w", err)
	}
	return schedule, nil
}

// CreateDueTasks legt Aufgaben für fällige Pläne an. FOR UPDATE prüft die
// Fälligkeit nach einer parallelen Änderung erneut, und der eindeutige Index
// uq_maintenance_tasks_open_occurrence verhindert doppelte Aufgaben zwischen Instanzen.
func (r *ScheduleRepo) CreateDueTasks(ctx context.Context, today string, limit int) (int, error) {
	tag, err := r.pool.Exec(ctx, `
		WITH due AS (
			SELECT s.id, s.tenant_id, s.equipment_id, s.name, s.notes, s.checklist, s.next_due_at
			FROM maintenance_schedules s
			WHERE s.is_active AND s.next_due_at <= $1::date
			  AND NOT EXISTS (
				SELECT 1 FROM maintenance_tasks t
				WHERE t.schedule_id = s.id AND t.schedule_due_on IS NOT NULL
				  AND t.status IN ('pending', 'in_progress'))
			ORDER BY s.next_due_at, s.id
			LIMIT $2
			FOR UPDATE OF s SKIP LOCKED
		), created AS (
			INSERT INTO maintenance_tasks (
				id, tenant_id, schedule_id, equipment_id, task_type, title, description,
				status, priority, due_date, schedule_due_on, checklist)
			SELECT gen_random_uuid(), d.tenant_id, d.id, d.equipment_id, 'maintenance', d.name, d.notes,
				'pending', 'medium', d.next_due_at, d.next_due_at,
				COALESCE((SELECT jsonb_agg(jsonb_build_object('text', step.value, 'done', false) ORDER BY step.position)
					FROM jsonb_array_elements_text(d.checklist) WITH ORDINALITY AS step(value, position)), '[]'::jsonb)
			FROM due d
			ON CONFLICT (schedule_id) WHERE schedule_due_on IS NOT NULL AND status IN ('pending', 'in_progress')
			DO NOTHING
			RETURNING id, tenant_id
		)
		INSERT INTO maintenance_logs (id, task_id, tenant_id, action, notes)
		SELECT gen_random_uuid(), id, tenant_id, 'created', 'Automatisch aus dem Wartungsplan erzeugt'
		FROM created`, today, limit)
	if err != nil {
		return 0, fmt.Errorf("schedule_repo: create due tasks: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

var _ domain.ScheduleRepository = (*ScheduleRepo)(nil)
