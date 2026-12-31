package application

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

// TaskRequest is the complete editable state of a task.
type TaskRequest struct {
	// ID may be chosen by the caller, so that repeating a request makes one task.
	ID               uuid.UUID  `json:"id"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	Status           string     `json:"status"`
	Priority         string     `json:"priority"`
	AssigneeID       *uuid.UUID `json:"assignee_id"`
	DueDate          string     `json:"due_date"`
	DueTime          string     `json:"due_time"`
	ProjectID        *uuid.UUID `json:"project_id"`
	CustomerID       *uuid.UUID `json:"customer_id"`
	EquipmentID      *uuid.UUID `json:"equipment_id"`
	ExpectedRevision int64      `json:"expected_revision"`
}

// TaskStatusRequest changes only the status, also for people without edit rights.
type TaskStatusRequest struct {
	Status           string `json:"status"`
	ExpectedRevision int64  `json:"expected_revision"`
}

type TaskService struct {
	repo      domain.TaskRepository
	directory domain.TaskDirectory
	wake      func()
	logger    zerolog.Logger
}

// NewTaskService: wake tells the reminder worker that a message is waiting.
func NewTaskService(repo domain.TaskRepository, directory domain.TaskDirectory, wake func(), logger zerolog.Logger) *TaskService {
	return &TaskService{repo: repo, directory: directory, wake: wake, logger: logger.With().Str("service", "task").Logger()}
}

func (s *TaskService) List(ctx context.Context, actor domain.TaskActor, filter domain.TaskFilter) ([]*domain.Task, int64, error) {
	switch filter.View {
	case "":
		filter.View = domain.TaskViewOpen
	case domain.TaskViewMine, domain.TaskViewOpen, domain.TaskViewOverdue, domain.TaskViewDone:
	default:
		return nil, 0, domain.ErrTaskView
	}
	tasks, total, err := s.repo.List(ctx, actor.Scope(), filter)
	if err != nil {
		return nil, 0, err
	}
	now := time.Now()
	for _, task := range tasks {
		task.Present(actor, now)
	}
	return tasks, total, nil
}

func (s *TaskService) Get(ctx context.Context, actor domain.TaskActor, id uuid.UUID) (*domain.Task, error) {
	task, err := s.repo.Get(ctx, actor.Scope(), id)
	if err != nil {
		return nil, err
	}
	return task.Present(actor, time.Now()), nil
}

func (s *TaskService) Create(ctx context.Context, actor domain.TaskActor, req TaskRequest) (*domain.Task, error) {
	if !actor.CanCreate() {
		return nil, domain.ErrTaskForbidden
	}
	task := &domain.Task{ID: req.ID, TenantID: actor.TenantID, CreatedBy: actor.UserID, Revision: 1}
	if task.ID == uuid.Nil {
		task.ID = uuid.New()
	} else if known, err := s.repo.Get(ctx, actor.Scope(), task.ID); err == nil {
		return known.Present(actor, time.Now()), nil
	} else if !errors.Is(err, domain.ErrTaskNotFound) {
		return nil, err
	}
	names, err := s.apply(ctx, actor, task, req)
	if err != nil {
		return nil, err
	}
	task.CreatedByName = s.actorName(ctx, actor, task, names)
	task.SetStatus(task.Status, actor.UserID, task.CreatedByName, time.Now())
	if err := s.repo.Create(ctx, task, recipient(actor, nil, task)); err != nil {
		return nil, err
	}
	s.wake()
	return s.Get(ctx, actor, task.ID)
}

func (s *TaskService) Update(ctx context.Context, actor domain.TaskActor, id uuid.UUID, req TaskRequest) (*domain.Task, error) {
	task, err := s.repo.Get(ctx, actor.Scope(), id)
	if err != nil {
		return nil, err
	}
	if !task.EditableBy(actor) {
		return nil, domain.ErrTaskForbidden
	}
	if task.Revision != req.ExpectedRevision {
		return nil, domain.ErrTaskChanged
	}
	before := task.AssigneeID
	names, err := s.apply(ctx, actor, task, req)
	if err != nil {
		return nil, err
	}
	name := ""
	if task.Status == domain.TaskDone && task.CompletedAt == nil {
		name = s.actorName(ctx, actor, task, names)
	}
	task.SetStatus(task.Status, actor.UserID, name, time.Now())
	if err := s.repo.Update(ctx, task, recipient(actor, before, task)); err != nil {
		return nil, err
	}
	s.wake()
	return s.afterChange(ctx, actor, task)
}

func (s *TaskService) SetStatus(ctx context.Context, actor domain.TaskActor, id uuid.UUID, req TaskStatusRequest) (*domain.Task, error) {
	if !domain.ValidTaskStatus(req.Status) {
		return nil, domain.ErrTaskStatus
	}
	task, err := s.repo.Get(ctx, actor.Scope(), id)
	if err != nil {
		return nil, err
	}
	if !task.CanSetStatus(actor, req.Status) {
		return nil, domain.ErrTaskForbidden
	}
	if task.Revision != req.ExpectedRevision {
		return nil, domain.ErrTaskChanged
	}
	name := ""
	if req.Status == domain.TaskDone && task.CompletedAt == nil {
		name = s.actorName(ctx, actor, task, nil)
	}
	task.SetStatus(req.Status, actor.UserID, name, time.Now())
	if err := s.repo.Update(ctx, task, nil); err != nil {
		return nil, err
	}
	return s.afterChange(ctx, actor, task)
}

func (s *TaskService) Delete(ctx context.Context, actor domain.TaskActor, id uuid.UUID) error {
	task, err := s.repo.Get(ctx, actor.Scope(), id)
	if err != nil {
		return err
	}
	if !task.DeletableBy(actor) {
		return domain.ErrTaskForbidden
	}
	return s.repo.Delete(ctx, actor.TenantID, id)
}

// afterChange answers with the saved state even if the change (for example a new
// responsible person) has just removed the task from the caller's view.
func (s *TaskService) afterChange(ctx context.Context, actor domain.TaskActor, task *domain.Task) (*domain.Task, error) {
	if task.VisibleTo(actor) {
		return s.Get(ctx, actor, task.ID)
	}
	return task.Present(actor, time.Now()), nil
}

// apply takes over the request. References are only checked when they change, so
// a task stays editable after its customer or device has been removed.
func (s *TaskService) apply(ctx context.Context, actor domain.TaskActor, task *domain.Task, req TaskRequest) (map[uuid.UUID]string, error) {
	task.Title, task.Description, task.Status, task.Priority = req.Title, req.Description, req.Status, req.Priority
	if err := task.Clean(); err != nil {
		return nil, err
	}
	if err := task.SetDue(req.DueDate, req.DueTime); err != nil {
		return nil, err
	}
	var err error
	if task.ProjectID, task.ProjectName, err = reference(task.ProjectID, task.ProjectName, req.ProjectID, func(id uuid.UUID) (string, error) {
		return s.repo.ProjectName(ctx, actor.TenantID, id)
	}); err != nil {
		return nil, err
	}
	if task.CustomerID, task.CustomerName, err = reference(task.CustomerID, task.CustomerName, req.CustomerID, func(id uuid.UUID) (string, error) {
		return s.directory.CustomerName(ctx, actor.Authorization, actor.TenantID, id)
	}); err != nil {
		return nil, err
	}
	if task.EquipmentID, task.EquipmentName, err = reference(task.EquipmentID, task.EquipmentName, req.EquipmentID, func(id uuid.UUID) (string, error) {
		return s.directory.EquipmentName(ctx, actor.Authorization, actor.TenantID, id)
	}); err != nil {
		return nil, err
	}
	var names map[uuid.UUID]string
	task.AssigneeID, task.AssigneeName, err = reference(task.AssigneeID, task.AssigneeName, req.AssigneeID, func(id uuid.UUID) (string, error) {
		if names, err = s.directory.UserNames(ctx, actor.Authorization); err != nil {
			return "", err
		}
		name, known := names[id]
		if !known {
			return "", domain.ErrTaskAssignee
		}
		return name, nil
	})
	return names, err
}

func reference(current *uuid.UUID, currentName string, next *uuid.UUID, resolve func(uuid.UUID) (string, error)) (*uuid.UUID, string, error) {
	if next == nil || *next == uuid.Nil {
		return nil, "", nil
	}
	if current != nil && *current == *next {
		return current, currentName, nil
	}
	name, err := resolve(*next)
	return next, name, err
}

// actorName never stops the change itself: the name is only for display.
func (s *TaskService) actorName(ctx context.Context, actor domain.TaskActor, task *domain.Task, names map[uuid.UUID]string) string {
	if task.AssigneeID != nil && *task.AssigneeID == actor.UserID && task.AssigneeName != "" {
		return task.AssigneeName
	}
	if task.CreatedBy == actor.UserID && task.CreatedByName != "" {
		return task.CreatedByName
	}
	if names == nil && actor.CanCreate() {
		var err error
		if names, err = s.directory.UserNames(ctx, actor.Authorization); err != nil {
			s.logger.Warn().Err(err).Msg("user names unavailable, using the e-mail address")
		}
	}
	if name := names[actor.UserID]; name != "" {
		return name
	}
	return actor.Email
}

// recipient is the newly responsible person, unless they assigned themselves.
func recipient(actor domain.TaskActor, before *uuid.UUID, task *domain.Task) *uuid.UUID {
	if task.AssigneeID == nil || task.Status == domain.TaskDone || *task.AssigneeID == actor.UserID || before != nil && *before == *task.AssigneeID {
		return nil
	}
	return task.AssigneeID
}
