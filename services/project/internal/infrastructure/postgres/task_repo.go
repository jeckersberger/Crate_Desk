package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

const taskColumns = `t.id,t.tenant_id,t.title,t.description,t.status,t.priority,t.assignee_id,t.assignee_name,t.due_at,t.overdue_at,
	t.project_id,COALESCE(p.name,''),t.customer_id,t.customer_name,t.equipment_id,t.equipment_name,t.created_by,t.created_by_name,
	t.completed_by,t.completed_by_name,t.completed_at,t.revision,t.created_at,t.updated_at`

const taskTables = ` FROM tasks t LEFT JOIN projects p ON p.id=t.project_id AND p.tenant_id=t.tenant_id`

// taskScope is the only place that decides which rows a user may read ($1 to $4).
const taskScope = ` WHERE t.tenant_id=$1 AND ($2 OR t.assignee_id=$3 OR ($4 AND (t.created_by=$3 OR t.project_id IS NOT NULL)))`

// TaskRepo stores tasks and their waiting notifications.
type TaskRepo struct{ pool *pgxpool.Pool }

func NewTaskRepo(pool *pgxpool.Pool) *TaskRepo { return &TaskRepo{pool: pool} }

func taskFields(t *domain.Task) []any {
	return []any{&t.ID, &t.TenantID, &t.Title, &t.Description, &t.Status, &t.Priority, &t.AssigneeID, &t.AssigneeName, &t.DueAt, &t.OverdueAt,
		&t.ProjectID, &t.ProjectName, &t.CustomerID, &t.CustomerName, &t.EquipmentID, &t.EquipmentName, &t.CreatedBy, &t.CreatedByName,
		&t.CompletedBy, &t.CompletedByName, &t.CompletedAt, &t.Revision, &t.CreatedAt, &t.UpdatedAt}
}

func scopeArgs(s domain.TaskScope) []any { return []any{s.TenantID, s.All, s.UserID, s.Team} }

func (r *TaskRepo) List(ctx context.Context, scope domain.TaskScope, f domain.TaskFilter) ([]*domain.Task, int64, error) {
	where, order := taskScope, ` ORDER BY t.overdue_at NULLS LAST, CASE t.priority WHEN 'high' THEN 0 WHEN 'normal' THEN 1 ELSE 2 END, t.created_at, t.id`
	args := scopeArgs(scope)
	switch f.View {
	case domain.TaskViewMine:
		where += ` AND t.status<>'done' AND t.assignee_id=$3`
	case domain.TaskViewOverdue:
		where += ` AND t.status<>'done' AND t.overdue_at<=NOW()`
	case domain.TaskViewDone:
		where += ` AND t.status='done'`
		order = ` ORDER BY t.completed_at DESC, t.id`
	default:
		where += ` AND t.status<>'done'`
	}
	if f.ProjectID != nil {
		args = append(args, *f.ProjectID)
		where += fmt.Sprintf(` AND t.project_id=$%d`, len(args))
	}
	if f.CustomerID != nil {
		args = append(args, *f.CustomerID)
		where += fmt.Sprintf(` AND t.customer_id=$%d`, len(args))
	}
	if f.From != "" {
		args = append(args, f.From)
		where += fmt.Sprintf(` AND t.due_at >= $%d::date::timestamp AT TIME ZONE 'Europe/Berlin'`, len(args))
	}
	if f.To != "" {
		args = append(args, f.To)
		where += fmt.Sprintf(` AND t.due_at < ($%d::date+1)::timestamp AT TIME ZONE 'Europe/Berlin'`, len(args))
	}
	if f.Search != "" {
		args = append(args, searchPattern(f.Search))
		where += fmt.Sprintf(` AND concat_ws(' ',t.title,t.description,t.assignee_name,p.name,t.customer_name,t.equipment_name) ILIKE $%d`, len(args))
	}
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+taskTables+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("task_repo: count: %w", err)
	}
	args = append(args, f.PerPage, (f.Page-1)*f.PerPage)
	rows, err := r.pool.Query(ctx, `SELECT `+taskColumns+taskTables+where+order+fmt.Sprintf(` LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("task_repo: list: %w", err)
	}
	tasks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.Task, error) {
		task := &domain.Task{}
		return task, row.Scan(taskFields(task)...)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("task_repo: list: %w", err)
	}
	return tasks, total, nil
}

func (r *TaskRepo) Get(ctx context.Context, scope domain.TaskScope, id uuid.UUID) (*domain.Task, error) {
	task := &domain.Task{}
	err := r.pool.QueryRow(ctx, `SELECT `+taskColumns+taskTables+taskScope+` AND t.id=$5`, append(scopeArgs(scope), id)...).Scan(taskFields(task)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("task_repo: get: %w", err)
	}
	return task, nil
}

func (r *TaskRepo) ProjectName(ctx context.Context, tenant, project uuid.UUID) (string, error) {
	var name string
	err := r.pool.QueryRow(ctx, `SELECT name FROM projects WHERE tenant_id=$1 AND id=$2`, tenant, project).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrTaskProject
	}
	return name, err
}

func (r *TaskRepo) Create(ctx context.Context, t *domain.Task, notify *uuid.UUID) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO tasks(id,tenant_id,title,description,status,priority,assignee_id,assignee_name,due_at,due_has_time,overdue_at,
				project_id,customer_id,customer_name,equipment_id,equipment_name,created_by,created_by_name,completed_by,completed_by_name,completed_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)`,
			t.ID, t.TenantID, t.Title, t.Description, t.Status, t.Priority, t.AssigneeID, t.AssigneeName, t.DueAt, t.HasTime(), t.OverdueAt,
			t.ProjectID, t.CustomerID, t.CustomerName, t.EquipmentID, t.EquipmentName, t.CreatedBy, t.CreatedByName, t.CompletedBy, t.CompletedByName, t.CompletedAt)
		if err != nil {
			return fmt.Errorf("task_repo: create: %w", err)
		}
		return queueAssigned(ctx, tx, t, notify)
	})
}

func (r *TaskRepo) Update(ctx context.Context, t *domain.Task, notify *uuid.UUID) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE tasks SET title=$4,description=$5,status=$6,priority=$7,assignee_id=$8,assignee_name=$9,due_at=$10,due_has_time=$11,
				overdue_at=$12,project_id=$13,customer_id=$14,customer_name=$15,equipment_id=$16,equipment_name=$17,completed_by=$18,completed_by_name=$19,
				completed_at=$20,revision=revision+1,updated_at=NOW()
			WHERE tenant_id=$1 AND id=$2 AND revision=$3 RETURNING revision`,
			t.TenantID, t.ID, t.Revision, t.Title, t.Description, t.Status, t.Priority, t.AssigneeID, t.AssigneeName, t.DueAt, t.HasTime(), t.OverdueAt,
			t.ProjectID, t.CustomerID, t.CustomerName, t.EquipmentID, t.EquipmentName, t.CompletedBy, t.CompletedByName, t.CompletedAt).Scan(&t.Revision)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrTaskChanged
		}
		if err != nil {
			return fmt.Errorf("task_repo: update: %w", err)
		}
		return queueAssigned(ctx, tx, t, notify)
	})
}

func queueAssigned(ctx context.Context, tx pgx.Tx, t *domain.Task, notify *uuid.UUID) error {
	if notify == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO task_notifications(tenant_id,task_id,user_id,kind,occurrence) VALUES($1,$2,$3,'assigned',$4) ON CONFLICT DO NOTHING`,
		t.TenantID, t.ID, *notify, t.Revision)
	if err != nil {
		return fmt.Errorf("task_repo: queue notification: %w", err)
	}
	return nil
}

func (r *TaskRepo) Delete(ctx context.Context, tenant, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM tasks WHERE tenant_id=$1 AND id=$2`, tenant, id)
	if err != nil {
		return fmt.Errorf("task_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrTaskNotFound
	}
	return nil
}

// QueueDue adds one message per reached deadline: at the given time, or at 8:00
// for a day without a time. Deadlines missed for more than two days, for example
// while the service was off, are not announced any more; the list shows them.
func (r *TaskRepo) QueueDue(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO task_notifications(tenant_id,task_id,user_id,kind,occurrence)
		SELECT t.tenant_id,t.id,t.assignee_id,'due',extract(epoch FROM t.due_at)::bigint FROM tasks t
		 WHERE t.status<>'done' AND t.assignee_id IS NOT NULL AND t.due_at>NOW()-interval '2 days'
		   AND t.due_at + CASE WHEN t.due_has_time THEN interval '0' ELSE interval '8 hours' END<=NOW()
		ON CONFLICT DO NOTHING`)
	if err != nil {
		return fmt.Errorf("task_repo: queue due: %w", err)
	}
	return nil
}

// Claim reserves waiting messages. The next attempt is scheduled right away, so a
// crash or a second instance cannot lose or duplicate a message. Messages that no
// longer apply (finished, handed on) are left out.
func (r *TaskRepo) Claim(ctx context.Context, limit int) ([]domain.TaskNotification, error) {
	rows, err := r.pool.Query(ctx, `WITH due AS (
			SELECT n.id FROM task_notifications n JOIN tasks t ON t.id=n.task_id AND t.tenant_id=n.tenant_id
			 WHERE n.sent_at IS NULL AND n.next_attempt_at<=NOW() AND n.created_at>NOW()-interval '2 days'
			   AND t.assignee_id=n.user_id AND t.status<>'done'
			 ORDER BY n.next_attempt_at LIMIT $1 FOR UPDATE OF n SKIP LOCKED
		), claimed AS (
			UPDATE task_notifications n SET attempts=n.attempts+1,next_attempt_at=NOW()+LEAST(power(2,n.attempts),60)*interval '1 minute'
			  FROM due WHERE n.id=due.id RETURNING n.id,n.user_id,n.kind,n.task_id)
		SELECT c.id,c.user_id,c.kind,`+taskColumns+taskTables+` JOIN claimed c ON c.task_id=t.id`, limit)
	if err != nil {
		return nil, fmt.Errorf("task_repo: claim: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (n domain.TaskNotification, err error) {
		return n, row.Scan(append([]any{&n.ID, &n.UserID, &n.Kind}, taskFields(&n.Task)...)...)
	})
}

func (r *TaskRepo) MarkSent(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE task_notifications SET sent_at=NOW() WHERE id=$1`, id)
	return err
}

var (
	_ domain.TaskRepository = (*TaskRepo)(nil)
	_ domain.TaskOutbox     = (*TaskRepo)(nil)
)
