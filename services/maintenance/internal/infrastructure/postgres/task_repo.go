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

const taskColumns = `
	id, tenant_id, schedule_id, equipment_id, task_type, title, description,
	status, priority, assigned_to, due_date, started_at, completed_at,
	cost, notes, checklist, completion_notes, schedule_due_on, hold_active, hold_quantity, created_by, created_at, updated_at`

type TaskRepo struct {
	pool *pgxpool.Pool
}

func NewTaskRepo(pool *pgxpool.Pool) *TaskRepo {
	return &TaskRepo{pool: pool}
}

func scanTask(row pgx.Row) (*domain.MaintenanceTask, error) {
	t := &domain.MaintenanceTask{}
	var description, notes, completionNotes *string
	var dueDate, scheduleDueOn *time.Time
	if err := row.Scan(
		&t.ID, &t.TenantID, &t.ScheduleID, &t.EquipmentID, &t.TaskType,
		&t.Title, &description, &t.Status, &t.Priority, &t.AssignedTo,
		&dueDate, &t.StartedAt, &t.CompletedAt, &t.Cost, &notes, &t.Checklist,
		&completionNotes, &scheduleDueOn, &t.HoldActive, &t.HoldQuantity, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		return nil, err
	}
	t.Description, t.Notes, t.CompletionNotes = text(description), text(notes), text(completionNotes)
	t.DueDate, t.ScheduleDueOn = dateText(dueDate), dateText(scheduleDueOn)
	return t, nil
}

func (r *TaskRepo) Create(ctx context.Context, task *domain.MaintenanceTask, log domain.MaintenanceLog) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO maintenance_tasks (
				id, tenant_id, schedule_id, equipment_id, task_type, title, description,
				status, priority, assigned_to, due_date, cost, notes, checklist, created_by, hold_active, hold_quantity
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
			RETURNING created_at, updated_at`,
			task.ID, task.TenantID, task.ScheduleID, task.EquipmentID, task.TaskType,
			task.Title, nilIfEmpty(task.Description), task.Status, task.Priority, task.AssignedTo,
			nilIfEmpty(task.DueDate), task.Cost, nilIfEmpty(task.Notes), task.Checklist, task.CreatedBy, task.HoldActive, task.HoldQuantity,
		).Scan(&task.CreatedAt, &task.UpdatedAt)
		if violates(err, "maintenance_tasks_pkey") {
			return domain.ErrAlreadySaved
		}
		if err != nil {
			return fmt.Errorf("task_repo: create: %w", err)
		}
		return insertLog(ctx, tx, task, log)
	})
}

func insertLog(ctx context.Context, tx pgx.Tx, task *domain.MaintenanceTask, log domain.MaintenanceLog) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO maintenance_logs (id, task_id, tenant_id, action, performed_by, notes, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, clock_timestamp())`,
		log.ID, task.ID, task.TenantID, log.Action, log.PerformedBy, nilIfEmpty(log.Notes))
	if err != nil {
		return fmt.Errorf("task_repo: log: %w", err)
	}
	return nil
}

func (r *TaskRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.MaintenanceTask, error) {
	return findTask(ctx, r.pool, id, tenantID, "")
}

func findTask(ctx context.Context, db queryer, id, tenantID uuid.UUID, suffix string) (*domain.MaintenanceTask, error) {
	query := fmt.Sprintf(`SELECT %s FROM maintenance_tasks WHERE id = $1 AND tenant_id = $2 %s`, taskColumns, suffix)
	task, err := scanTask(db.QueryRow(ctx, query, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("task_repo: get_by_id: %w", err)
	}
	return task, nil
}

func (r *TaskRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.TaskFilter) ([]*domain.MaintenanceTask, int64, error) {
	where := conditions{}
	where.add("tenant_id = $%d", tenantID)
	if filter.EquipmentID != nil {
		where.add("equipment_id = $%d", *filter.EquipmentID)
	}
	if filter.ScheduleID != nil {
		where.add("schedule_id = $%d", *filter.ScheduleID)
	}
	if filter.Status != "" {
		where.add("status = $%d", filter.Status)
	}
	if filter.TaskType != "" {
		where.add("task_type = $%d", filter.TaskType)
	}
	order := "created_at DESC, id"
	switch filter.State {
	case "open":
		where.clauses = append(where.clauses, "status IN ('pending', 'in_progress')")
		order = "due_date ASC NULLS LAST, created_at, id"
	case "closed":
		where.clauses = append(where.clauses, "status IN ('completed', 'cancelled')")
		order = "updated_at DESC, id"
	}
	clause := strings.Join(where.clauses, " AND ")

	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM maintenance_tasks WHERE `+clause, where.args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("task_repo: list count: %w", err)
	}
	limit, offset := pageBounds(filter.Page, filter.PerPage)
	query := fmt.Sprintf(
		`SELECT %s FROM maintenance_tasks WHERE %s ORDER BY %s LIMIT %s OFFSET %s`,
		taskColumns, clause, order, where.next(limit), where.next(offset),
	)
	rows, err := r.pool.Query(ctx, query, where.args...)
	if err != nil {
		return nil, 0, fmt.Errorf("task_repo: list query: %w", err)
	}
	items, err := collect(rows, scanTask)
	if err != nil {
		return nil, 0, fmt.Errorf("task_repo: list: %w", err)
	}
	return items, total, nil
}

func (r *TaskRepo) Modify(ctx context.Context, id, tenantID uuid.UUID, change func(*domain.MaintenanceTask) (domain.TaskChange, error)) (*domain.MaintenanceTask, error) {
	var task *domain.MaintenanceTask
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		if task, err = findTask(ctx, tx, id, tenantID, "FOR UPDATE"); err != nil {
			return err
		}
		result, err := change(task)
		if err != nil {
			return err
		}
		if err := saveTask(ctx, tx, task); err != nil {
			return err
		}
		if err := insertLog(ctx, tx, task, result.Log); err != nil {
			return err
		}
		if result.Schedule == nil || task.ScheduleID == nil {
			return nil
		}
		_, err = modifySchedule(ctx, tx, *task.ScheduleID, tenantID, func(schedule *domain.MaintenanceSchedule) error {
			result.Schedule(schedule)
			return nil
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return task, nil
}

func saveTask(ctx context.Context, tx pgx.Tx, task *domain.MaintenanceTask) error {
	err := tx.QueryRow(ctx, `
		UPDATE maintenance_tasks SET
			title = $3, description = $4, task_type = $5, status = $6, priority = $7,
			assigned_to = $8, due_date = $9, started_at = $10, completed_at = $11,
			cost = $12, notes = $13, checklist = $14, completion_notes = $15, hold_active = $16, hold_quantity = $17, updated_at = clock_timestamp()
		WHERE id = $1 AND tenant_id = $2
		RETURNING started_at, completed_at, updated_at`,
		task.ID, task.TenantID, task.Title, nilIfEmpty(task.Description), task.TaskType,
		task.Status, task.Priority, task.AssignedTo, nilIfEmpty(task.DueDate),
		task.StartedAt, task.CompletedAt, task.Cost, nilIfEmpty(task.Notes),
		task.Checklist, nilIfEmpty(task.CompletionNotes), task.HoldActive, task.HoldQuantity,
	).Scan(&task.StartedAt, &task.CompletedAt, &task.UpdatedAt)
	if violates(err, "uq_maintenance_tasks_open_occurrence") {
		return domain.ErrOccurrenceOpen
	}
	if err != nil {
		return fmt.Errorf("task_repo: update: %w", err)
	}
	return nil
}

func (r *TaskRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM maintenance_tasks WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if err != nil {
		return fmt.Errorf("task_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrTaskNotFound
	}
	return nil
}

var _ domain.TaskRepository = (*TaskRepo)(nil)
