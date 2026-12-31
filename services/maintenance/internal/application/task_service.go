package application

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// NullableID unterscheidet "nicht angegeben" von "ausdrücklich leer" (null oder "").
type NullableID struct {
	Set   bool
	Value *uuid.UUID
}

func (n *NullableID) UnmarshalJSON(raw []byte) error {
	n.Set, n.Value = true, nil
	if bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte(`""`)) {
		return nil
	}
	var id uuid.UUID
	if err := json.Unmarshal(raw, &id); err != nil {
		return err
	}
	n.Value = &id
	return nil
}

type CreateTaskRequest struct {
	// ID vergibt der Aufrufer, damit eine Wiederholung denselben Vorgang meint.
	ID *uuid.UUID `json:"id"`
	// HoldQuantity ist bei Reparaturen die zu sperrende Menge; ohne Angabe alles.
	HoldQuantity *int                   `json:"hold_quantity"`
	ScheduleID   *uuid.UUID             `json:"schedule_id"`
	EquipmentID  uuid.UUID              `json:"equipment_id"`
	TaskType     string                 `json:"task_type"`
	Title        string                 `json:"title"`
	Description  string                 `json:"description"`
	Priority     string                 `json:"priority"`
	AssignedTo   *uuid.UUID             `json:"assigned_to"`
	DueDate      string                 `json:"due_date"`
	Cost         *int64                 `json:"cost"`
	Notes        string                 `json:"notes"`
	Checklist    []domain.ChecklistItem `json:"checklist"`
}

type UpdateTaskRequest struct {
	Title       *string                 `json:"title"`
	Description *string                 `json:"description"`
	TaskType    *string                 `json:"task_type"`
	Status      *string                 `json:"status"`
	Priority    *string                 `json:"priority"`
	AssignedTo  NullableID              `json:"assigned_to"`
	DueDate     *string                 `json:"due_date"`
	Cost        *int64                  `json:"cost"`
	Notes       *string                 `json:"notes"`
	Checklist   *[]domain.ChecklistItem `json:"checklist"`
	// Reason steht im Verlauf, zum Beispiel der Grund für einen Abbruch.
	Reason string `json:"reason"`
	// UpdatedAt ist der Stand, den der Aufrufer bearbeitet hat.
	UpdatedAt *time.Time `json:"updated_at"`
}

func (r UpdateTaskRequest) editsFields() bool {
	return r.Title != nil || r.Description != nil || r.TaskType != nil || r.Priority != nil ||
		r.AssignedTo.Set || r.DueDate != nil || r.Cost != nil || r.Notes != nil || r.Checklist != nil
}

type CompleteTaskRequest struct {
	Checklist       *[]domain.ChecklistItem `json:"checklist"`
	CompletionNotes string                  `json:"completion_notes"`
	Cost            *int64                  `json:"cost"`
	UpdatedAt       *time.Time              `json:"updated_at"`
}

type TaskService struct {
	taskRepo     domain.TaskRepository
	scheduleRepo domain.ScheduleRepository
	logRepo      domain.LogRepository
	holds        *HoldService
	inventory    domain.Inventory
	crew         domain.Crew
	calendar     Calendar
	logger       zerolog.Logger
}

func NewTaskService(taskRepo domain.TaskRepository, scheduleRepo domain.ScheduleRepository, logRepo domain.LogRepository,
	holds *HoldService, inventory domain.Inventory, crew domain.Crew, calendar Calendar, logger zerolog.Logger,
) *TaskService {
	return &TaskService{
		taskRepo:     taskRepo,
		scheduleRepo: scheduleRepo,
		logRepo:      logRepo,
		holds:        holds,
		inventory:    inventory,
		crew:         crew,
		calendar:     calendar,
		logger:       logger.With().Str("service", "task").Logger(),
	}
}

// Create legt eine Aufgabe an. Eine Reparatur sperrt das Gerät vor dem Speichern.
func (s *TaskService) Create(ctx context.Context, actor Actor, req CreateTaskRequest) (*domain.MaintenanceTask, error) {
	task := &domain.MaintenanceTask{
		ID:          requestID(req.ID),
		TenantID:    actor.TenantID,
		ScheduleID:  req.ScheduleID,
		EquipmentID: req.EquipmentID,
		TaskType:    req.TaskType,
		Title:       req.Title,
		Description: req.Description,
		Status:      domain.TaskPending,
		Priority:    req.Priority,
		AssignedTo:  req.AssignedTo,
		DueDate:     req.DueDate,
		Notes:       req.Notes,
		Checklist:   req.Checklist,
		CreatedBy:   &actor.UserID,
	}
	if task.TaskType == "" {
		task.TaskType = domain.TaskTypeMaintenance
	}
	if req.Cost != nil {
		task.Cost = *req.Cost
	}
	if err := task.Validate(); err != nil {
		return nil, err
	}
	if err := s.checkSchedule(ctx, task); err != nil {
		return nil, err
	}
	if req.ID != nil {
		saved, err := s.taskRepo.GetByID(ctx, task.ID, actor.TenantID)
		if !stderrors.Is(err, domain.ErrTaskNotFound) {
			return repeated(saved, task, err)
		}
	}
	if err := s.prepare(ctx, actor, nil, task, req.HoldQuantity); err != nil {
		return nil, err
	}
	// Ab hier kann eine Sperre bestehen; ein Verbindungsabbruch soll das Speichern nicht verhindern.
	ctx = context.WithoutCancel(ctx)
	err := s.taskRepo.Create(ctx, task, newLog("created", actor.UserID, ""))
	if stderrors.Is(err, domain.ErrAlreadySaved) {
		saved, findErr := s.taskRepo.GetByID(ctx, task.ID, actor.TenantID)
		return repeated(saved, task, findErr)
	}
	if err != nil {
		return nil, s.holds.saveFailed(fmt.Errorf("create task: %w", err), task.Lock())
	}
	s.logger.Info().Str("task_id", task.ID.String()).Msg("maintenance task created")
	if req.ID != nil && !task.NeedsHold() {
		// Ein früherer Versuch mit derselben ID kann als Reparatur gesperrt haben.
		s.holds.releaseSaved(ctx, actor, task.Lock())
	}
	return task, nil
}

// prepare prüft neue Verweise auf Gerät und Crew und setzt die Verleihsperre, wenn
// die Aufgabe das Gerät neu sperrt. before ist nil beim Anlegen.
func (s *TaskService) prepare(ctx context.Context, actor Actor, before, after *domain.MaintenanceTask, wanted *int) error {
	assigned := after.AssignedTo != nil && (before == nil || before.AssignedTo == nil || *before.AssignedTo != *after.AssignedTo)
	locks := after.NeedsHold() && (before == nil || !before.NeedsHold())
	remote, cancel := context.WithTimeout(ctx, s.holds.timeout)
	defer cancel()
	if assigned {
		if err := s.crew.Member(remote, actor.Authorization, actor.TenantID, *after.AssignedTo); err != nil {
			return err
		}
	}
	if before != nil && !locks {
		return nil
	}
	equipment, err := s.inventory.Equipment(remote, actor.Authorization, actor.TenantID, after.EquipmentID)
	if err != nil || !locks {
		return err
	}
	if after.HoldQuantity, err = s.holds.place(remote, actor, after.Lock(), equipment, wanted); err != nil {
		return err
	}
	after.HoldActive = true
	return nil
}

// modify ändert eine Aufgabe: neue Sperren vor dem Speichern, entfallene danach.
func (s *TaskService) modify(ctx context.Context, id uuid.UUID, actor Actor, change func(*domain.MaintenanceTask) (domain.TaskChange, error)) (*domain.MaintenanceTask, error) {
	before, err := s.taskRepo.GetByID(ctx, id, actor.TenantID)
	if err != nil {
		return nil, err
	}
	preview := *before
	if _, err := change(&preview); err != nil {
		return nil, err
	}
	// Nur eine hier gesetzte Sperre zählt bei einem Speicherfehler.
	preview.HoldActive = false
	if err := s.prepare(ctx, actor, before, &preview, nil); err != nil {
		return nil, err
	}
	placed := preview.NeedsHold() && !before.NeedsHold()
	ctx = context.WithoutCancel(ctx)
	task, err := s.taskRepo.Modify(ctx, id, actor.TenantID, func(task *domain.MaintenanceTask) (domain.TaskChange, error) {
		result, err := change(task)
		if placed {
			task.HoldActive, task.HoldQuantity = true, preview.HoldQuantity
		}
		return result, err
	})
	if err != nil {
		return nil, s.holds.saveFailed(err, preview.Lock())
	}
	if task.HoldActive && !task.NeedsHold() && s.holds.releaseSaved(ctx, actor, task.Lock()) {
		task.HoldActive, task.HoldQuantity = false, 0
	}
	return task, nil
}

// checkSchedule verhindert Verweise auf Pläne anderer Mandanten oder Geräte.
func (s *TaskService) checkSchedule(ctx context.Context, task *domain.MaintenanceTask) error {
	if task.ScheduleID == nil {
		return nil
	}
	schedule, err := s.scheduleRepo.GetByID(ctx, *task.ScheduleID, task.TenantID)
	var appErr *apperrors.AppError
	if stderrors.As(err, &appErr) && appErr.Code == apperrors.ErrNotFound.Code {
		return domain.ErrScheduleMismatch
	}
	if err != nil {
		return err
	}
	if schedule.EquipmentID != task.EquipmentID {
		return domain.ErrScheduleMismatch
	}
	return nil
}

func (s *TaskService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.MaintenanceTask, error) {
	return s.taskRepo.GetByID(ctx, id, tenantID)
}

func (s *TaskService) List(ctx context.Context, tenantID uuid.UUID, filter domain.TaskFilter) ([]*domain.MaintenanceTask, int64, error) {
	return s.taskRepo.List(ctx, tenantID, filter)
}

// Update ändert Felder einer offenen Aufgabe und/oder ihren Status.
func (s *TaskService) Update(ctx context.Context, id uuid.UUID, actor Actor, req UpdateTaskRequest) (*domain.MaintenanceTask, error) {
	return s.modify(ctx, id, actor, func(task *domain.MaintenanceTask) (domain.TaskChange, error) {
		change := domain.TaskChange{Log: newLog("updated", actor.UserID, req.Reason)}
		if req.UpdatedAt != nil && !req.UpdatedAt.Equal(task.UpdatedAt) {
			return change, domain.ErrStale
		}
		if req.editsFields() {
			if !task.IsOpen() {
				return change, domain.ErrTaskClosed
			}
			req.apply(task)
			if err := task.Validate(); err != nil {
				return change, err
			}
		}
		if req.Status == nil || *req.Status == task.Status {
			return change, nil
		}
		action, err := task.ChangeStatus(*req.Status, s.calendar.Now())
		if err != nil {
			return change, err
		}
		change.Log.Action = action
		if task.Status == domain.TaskCancelled {
			change.Schedule = func(schedule *domain.MaintenanceSchedule) {
				schedule.SkipOccurrence(task.ScheduleDueOn, s.calendar.Now())
			}
		}
		return change, nil
	})
}

func (r UpdateTaskRequest) apply(task *domain.MaintenanceTask) {
	assign(&task.Title, r.Title)
	assign(&task.Description, r.Description)
	assign(&task.TaskType, r.TaskType)
	assign(&task.Priority, r.Priority)
	assign(&task.DueDate, r.DueDate)
	assign(&task.Cost, r.Cost)
	assign(&task.Notes, r.Notes)
	assign(&task.Checklist, r.Checklist)
	if r.AssignedTo.Set {
		task.AssignedTo = r.AssignedTo.Value
	}
}

// Complete schließt die Aufgabe ab und schreibt den zugehörigen Wartungsplan fort.
func (s *TaskService) Complete(ctx context.Context, id uuid.UUID, actor Actor, req CompleteTaskRequest) (*domain.MaintenanceTask, error) {
	task, err := s.modify(ctx, id, actor, func(task *domain.MaintenanceTask) (domain.TaskChange, error) {
		change := domain.TaskChange{Log: newLog("completed", actor.UserID, req.CompletionNotes)}
		if task.Status == domain.TaskCompleted {
			return change, domain.ErrTaskAlreadyCompleted
		}
		if req.UpdatedAt != nil && !req.UpdatedAt.Equal(task.UpdatedAt) {
			return change, domain.ErrStale
		}
		assign(&task.Checklist, req.Checklist)
		assign(&task.Cost, req.Cost)
		task.CompletionNotes = req.CompletionNotes
		now := s.calendar.Now()
		if err := task.Complete(now); err != nil {
			return change, err
		}
		change.Schedule = func(schedule *domain.MaintenanceSchedule) { schedule.RecordPerformed(now, now) }
		return change, nil
	})
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("task_id", task.ID.String()).Msg("maintenance task completed")
	return task, nil
}

// Delete entfernt die Aufgabe samt Verlauf. Mit aktiver Verleihsperre geht das
// nicht, sonst bliebe das Gerät ohne erkennbaren Grund gesperrt.
func (s *TaskService) Delete(ctx context.Context, id uuid.UUID, actor Actor) error {
	task, err := s.taskRepo.GetByID(ctx, id, actor.TenantID)
	if err != nil {
		return err
	}
	if task.HoldActive {
		return domain.ErrHoldActive
	}
	if err := s.taskRepo.Delete(ctx, id, actor.TenantID); err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	s.logger.Info().Str("task_id", id.String()).Str("user_id", actor.UserID.String()).Msg("maintenance task deleted")
	return nil
}

func (s *TaskService) ListLogs(ctx context.Context, taskID, tenantID uuid.UUID, filter domain.LogFilter) ([]*domain.MaintenanceLog, int64, error) {
	return s.logRepo.ListByTask(ctx, taskID, tenantID, filter)
}

func newLog(action string, userID uuid.UUID, notes string) domain.MaintenanceLog {
	return domain.MaintenanceLog{ID: uuid.New(), Action: action, PerformedBy: &userID, Notes: strings.TrimSpace(notes)}
}

// RepairCosts liefert Anzahl und Kosten der Reparaturen je Gerät für einen Zeitraum.
func (s *TaskService) RepairCosts(ctx context.Context, tenantID uuid.UUID, from, to string) ([]domain.RepairCost, error) {
	first, fromErr := time.Parse(time.DateOnly, from)
	last, toErr := time.Parse(time.DateOnly, to)
	if fromErr != nil || toErr != nil || last.Before(first) {
		return nil, domain.ErrInvalidPeriod
	}
	return s.taskRepo.RepairCosts(ctx, tenantID, from, to)
}
