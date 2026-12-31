package application

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// dueTaskBatch begrenzt, wie viele Aufgaben ein Durchgang in einer Transaktion anlegt.
const dueTaskBatch = 200

type CreateScheduleRequest struct {
	EquipmentID  uuid.UUID `json:"equipment_id"`
	Name         string    `json:"name"`
	IntervalDays *int      `json:"interval_days"`
	NextDueAt    string    `json:"next_due_at"`
	IsActive     *bool     `json:"is_active"`
	Notes        string    `json:"notes"`
	Checklist    []string  `json:"checklist"`
}

type UpdateScheduleRequest struct {
	Name         *string    `json:"name"`
	IntervalDays *int       `json:"interval_days"`
	NextDueAt    *string    `json:"next_due_at"`
	IsActive     *bool      `json:"is_active"`
	Notes        *string    `json:"notes"`
	Checklist    *[]string  `json:"checklist"`
	UpdatedAt    *time.Time `json:"updated_at"`
}

type ScheduleService struct {
	repo      domain.ScheduleRepository
	inventory domain.Inventory
	calendar  Calendar
	logger    zerolog.Logger
}

func NewScheduleService(repo domain.ScheduleRepository, inventory domain.Inventory, calendar Calendar, logger zerolog.Logger) *ScheduleService {
	return &ScheduleService{
		repo:      repo,
		inventory: inventory,
		calendar:  calendar,
		logger:    logger.With().Str("service", "schedule").Logger(),
	}
}

func (s *ScheduleService) Create(ctx context.Context, actor Actor, req CreateScheduleRequest) (*domain.MaintenanceSchedule, error) {
	schedule := &domain.MaintenanceSchedule{
		ID:           uuid.New(),
		TenantID:     actor.TenantID,
		EquipmentID:  req.EquipmentID,
		Name:         req.Name,
		IntervalDays: 365,
		NextDueAt:    req.NextDueAt,
		IsActive:     req.IsActive == nil || *req.IsActive,
		Notes:        req.Notes,
		Checklist:    req.Checklist,
	}
	if req.IntervalDays != nil {
		schedule.IntervalDays = *req.IntervalDays
	}
	schedule.ScheduleFirstDue(s.calendar.Now())
	if err := schedule.Validate(); err != nil {
		return nil, err
	}
	remote, cancel := context.WithTimeout(ctx, remoteTimeout)
	defer cancel()
	if _, err := s.inventory.Equipment(remote, actor.Authorization, actor.TenantID, schedule.EquipmentID); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, schedule); err != nil {
		return nil, fmt.Errorf("create schedule: %w", err)
	}
	s.logger.Info().Str("schedule_id", schedule.ID.String()).Msg("maintenance schedule created")
	return schedule, nil
}

func (s *ScheduleService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.MaintenanceSchedule, error) {
	return s.repo.GetByID(ctx, id, tenantID)
}

func (s *ScheduleService) List(ctx context.Context, tenantID uuid.UUID, filter domain.ScheduleFilter) ([]*domain.MaintenanceSchedule, int64, error) {
	return s.repo.List(ctx, tenantID, filter)
}

func (s *ScheduleService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateScheduleRequest) (*domain.MaintenanceSchedule, error) {
	return s.repo.Modify(ctx, id, tenantID, func(schedule *domain.MaintenanceSchedule) error {
		if req.UpdatedAt != nil && !req.UpdatedAt.Equal(schedule.UpdatedAt) {
			return domain.ErrStale
		}
		assign(&schedule.Name, req.Name)
		assign(&schedule.IntervalDays, req.IntervalDays)
		assign(&schedule.NextDueAt, req.NextDueAt)
		assign(&schedule.IsActive, req.IsActive)
		assign(&schedule.Notes, req.Notes)
		assign(&schedule.Checklist, req.Checklist)
		return schedule.Validate()
	})
}

// CreateDueTasks legt für alle fälligen Pläne die Aufgaben an.
func (s *ScheduleService) CreateDueTasks(ctx context.Context) (int, error) {
	total := 0
	for {
		created, err := s.repo.CreateDueTasks(ctx, s.calendar.Today(), dueTaskBatch)
		total += created
		if err != nil || created < dueTaskBatch {
			return total, err
		}
	}
}

// RunDueTasks prüft sofort und danach in festem Abstand auf fällige Pläne,
// bis ctx beendet wird. Mehrere Instanzen dürfen gleichzeitig laufen.
func (s *ScheduleService) RunDueTasks(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		created, err := s.CreateDueTasks(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger.Error().Err(err).Msg("creating due maintenance tasks failed")
		}
		if created > 0 {
			s.logger.Info().Int("tasks", created).Msg("due maintenance tasks created")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func assign[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}
