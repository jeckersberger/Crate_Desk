package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

type CreateProjectRequest struct {
	Name          string     `json:"name"`
	ProjectNumber string     `json:"project_number,omitempty"`
	Description   string     `json:"description,omitempty"`
	CustomerID    *uuid.UUID `json:"customer_id,omitempty"`
	ContactName   string     `json:"contact_name,omitempty"`
	ContactEmail  string     `json:"contact_email,omitempty"`
	ContactPhone  string     `json:"contact_phone,omitempty"`
	VenueName     string     `json:"venue_name,omitempty"`
	VenueAddress  string     `json:"venue_address,omitempty"`
	VenueLat      *float64   `json:"venue_lat,omitempty"`
	VenueLng      *float64   `json:"venue_lng,omitempty"`
	StartDate     *string    `json:"start_date,omitempty"`
	EndDate       *string    `json:"end_date,omitempty"`
	SetupDate     *string    `json:"setup_date,omitempty"`
	TeardownDate  *string    `json:"teardown_date,omitempty"`
	// Exact times (RFC 3339) replace the date next to them; empty drops the time.
	StartAt    *string    `json:"start_at,omitempty"`
	EndAt      *string    `json:"end_at,omitempty"`
	SetupAt    *string    `json:"setup_at,omitempty"`
	TeardownAt *string    `json:"teardown_at,omitempty"`
	Color      string     `json:"color,omitempty"`
	Budget     int64      `json:"budget"`
	Currency   string     `json:"currency,omitempty"`
	ManagerID  *uuid.UUID `json:"manager_id,omitempty"`
	Notes      string     `json:"notes,omitempty"`
	Status     string     `json:"status,omitempty"`
}

type UpdateProjectRequest struct {
	OperationID   uuid.UUID  `json:"operation_id,omitempty"`
	Name          *string    `json:"name,omitempty"`
	ProjectNumber *string    `json:"project_number,omitempty"`
	Description   *string    `json:"description,omitempty"`
	CustomerID    *uuid.UUID `json:"customer_id,omitempty"`
	ContactName   *string    `json:"contact_name,omitempty"`
	ContactEmail  *string    `json:"contact_email,omitempty"`
	ContactPhone  *string    `json:"contact_phone,omitempty"`
	VenueName     *string    `json:"venue_name,omitempty"`
	VenueAddress  *string    `json:"venue_address,omitempty"`
	VenueLat      *float64   `json:"venue_lat,omitempty"`
	VenueLng      *float64   `json:"venue_lng,omitempty"`
	StartDate     *string    `json:"start_date,omitempty"`
	EndDate       *string    `json:"end_date,omitempty"`
	SetupDate     *string    `json:"setup_date,omitempty"`
	TeardownDate  *string    `json:"teardown_date,omitempty"`
	// Exact times (RFC 3339) replace the date next to them; empty drops the time.
	StartAt    *string    `json:"start_at,omitempty"`
	EndAt      *string    `json:"end_at,omitempty"`
	SetupAt    *string    `json:"setup_at,omitempty"`
	TeardownAt *string    `json:"teardown_at,omitempty"`
	Color      *string    `json:"color,omitempty"`
	Budget     *int64     `json:"budget,omitempty"`
	Currency   *string    `json:"currency,omitempty"`
	ManagerID  *uuid.UUID `json:"manager_id,omitempty"`
	Notes      *string    `json:"notes,omitempty"`
	Status     *string    `json:"status,omitempty"`
}

type UpdateProjectStatusRequest struct {
	OperationID uuid.UUID `json:"operation_id,omitempty"`
	Status      string    `json:"status"`
}

type AddProjectEquipmentRequest struct {
	EquipmentID    uuid.UUID `json:"equipment_id"`
	Quantity       int       `json:"quantity"`
	AllocatedFrom  *string   `json:"allocated_from,omitempty"`
	AllocatedUntil *string   `json:"allocated_until,omitempty"`
	Notes          string    `json:"notes,omitempty"`
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

type ProjectService struct {
	projectRepo   domain.ProjectRepository
	equipmentRepo domain.ProjectEquipmentRepository
	packlistRepo  domain.PacklistRepository
	logger        zerolog.Logger
}

func NewProjectService(
	projectRepo domain.ProjectRepository,
	equipmentRepo domain.ProjectEquipmentRepository,
	packlistRepo domain.PacklistRepository,
	logger zerolog.Logger,
) *ProjectService {
	return &ProjectService{
		projectRepo:   projectRepo,
		equipmentRepo: equipmentRepo,
		packlistRepo:  packlistRepo,
		logger:        logger.With().Str("service", "project").Logger(),
	}
}

// newProject validates a request and builds the project without storing it.
func newProject(tenantID uuid.UUID, req CreateProjectRequest) (*domain.Project, error) {
	status := domain.ProjectStatusDraft
	if req.Status != "" {
		p := &domain.Project{}
		if !p.ValidateStatus(req.Status) {
			return nil, domain.ErrInvalidProjectStatus
		}
		status = req.Status
	}

	now := time.Now()
	project := &domain.Project{
		ID:            uuid.New(),
		TenantID:      tenantID,
		Name:          strings.TrimSpace(req.Name),
		ProjectNumber: req.ProjectNumber,
		Description:   req.Description,
		Status:        status,
		CustomerID:    req.CustomerID,
		ContactName:   req.ContactName,
		ContactEmail:  req.ContactEmail,
		ContactPhone:  req.ContactPhone,
		VenueName:     req.VenueName,
		VenueAddress:  req.VenueAddress,
		VenueLat:      req.VenueLat,
		VenueLng:      req.VenueLng,
		Color:         req.Color,
		Budget:        req.Budget,
		Currency:      req.Currency,
		ManagerID:     req.ManagerID,
		Notes:         req.Notes,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if project.Color == "" {
		project.Color = "#3b82f6"
	}
	if project.Currency == "" {
		project.Currency = "EUR"
	}

	if err := applyProjectDates(project, projectTimes{req.StartDate, req.EndDate, req.SetupDate, req.TeardownDate, req.StartAt, req.EndAt, req.SetupAt, req.TeardownAt}); err != nil {
		return nil, err
	}
	if err := validateProjectBudget(project.Budget); err != nil {
		return nil, err
	}
	if err := validateProjectFields(project); err != nil {
		return nil, err
	}
	return project, nil
}

func (s *ProjectService) Create(ctx context.Context, tenantID uuid.UUID, req CreateProjectRequest) (*domain.Project, error) {
	project, err := newProject(tenantID, req)
	if err != nil {
		return nil, err
	}
	if err := s.projectRepo.Create(ctx, project); err != nil {
		s.logger.Error().Err(err).Str("tenant_id", tenantID.String()).Msg("failed to create project")
		return nil, fmt.Errorf("create project: %w", err)
	}

	s.logger.Info().Str("project_id", project.ID.String()).Str("tenant_id", tenantID.String()).Msg("project created")
	return project, nil
}

func (s *ProjectService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Project, error) {
	project, err := s.projectRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get project: %w", err)
	}
	return project, nil
}

func (s *ProjectService) List(ctx context.Context, tenantID uuid.UUID, filter domain.ProjectFilter) ([]*domain.Project, int64, error) {
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PerPage < 1 {
		filter.PerPage = 20
	}

	items, total, err := s.projectRepo.List(ctx, tenantID, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("list projects: %w", err)
	}
	return items, total, nil
}

func (s *ProjectService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateProjectRequest) (*domain.Project, error) {
	existing, err := s.projectRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("update project – fetch: %w", err)
	}
	// Validate before applying metadata so a rejected status cannot mutate a
	// repository-owned object or reach the persistence layer.
	if req.Status != nil {
		if err := existing.ValidateStatusChange(*req.Status); err != nil {
			return nil, err
		}
	}

	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.ProjectNumber != nil {
		existing.ProjectNumber = *req.ProjectNumber
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.CustomerID != nil {
		existing.CustomerID = req.CustomerID
		// The nil UUID removes the customer; a missing field keeps it.
		if *req.CustomerID == uuid.Nil {
			existing.CustomerID = nil
		}
	}
	if req.ContactName != nil {
		existing.ContactName = *req.ContactName
	}
	if req.ContactEmail != nil {
		existing.ContactEmail = *req.ContactEmail
	}
	if req.ContactPhone != nil {
		existing.ContactPhone = *req.ContactPhone
	}
	if req.VenueName != nil {
		existing.VenueName = *req.VenueName
	}
	if req.VenueAddress != nil {
		existing.VenueAddress = *req.VenueAddress
	}
	if req.VenueLat != nil {
		existing.VenueLat = req.VenueLat
	}
	if req.VenueLng != nil {
		existing.VenueLng = req.VenueLng
	}
	if req.Color != nil {
		existing.Color = *req.Color
	}
	if req.Budget != nil {
		if err := validateProjectBudget(*req.Budget); err != nil {
			return nil, err
		}
		existing.Budget = *req.Budget
	}
	if req.Currency != nil {
		existing.Currency = *req.Currency
	}
	if req.ManagerID != nil {
		existing.ManagerID = req.ManagerID
	}
	if req.Notes != nil {
		existing.Notes = *req.Notes
	}
	if err := applyProjectDates(existing, projectTimes{req.StartDate, req.EndDate, req.SetupDate, req.TeardownDate, req.StartAt, req.EndAt, req.SetupAt, req.TeardownAt}); err != nil {
		return nil, err
	}
	if err := validateProjectFields(existing); err != nil {
		return nil, err
	}

	if req.Status != nil {
		existing.Status = *req.Status
	}

	existing.UpdatedAt = time.Now()

	if err := s.projectRepo.Update(ctx, existing); err != nil {
		return nil, fmt.Errorf("update project: %w", err)
	}

	s.logger.Info().Str("project_id", id.String()).Str("tenant_id", tenantID.String()).Msg("project updated")
	return existing, nil
}

func (s *ProjectService) UpdateStatus(ctx context.Context, id, tenantID uuid.UUID, req UpdateProjectStatusRequest) error {
	p := &domain.Project{}
	if !p.ValidateStatus(req.Status) {
		return domain.ErrInvalidProjectStatus
	}

	// Fetch current project to validate state transition.
	existing, err := s.projectRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return fmt.Errorf("update project status – fetch: %w", err)
	}

	if err := existing.ValidateStatusChange(req.Status); err != nil {
		s.logger.Warn().
			Str("project_id", id.String()).
			Str("current_status", existing.Status).
			Str("requested_status", req.Status).
			Msg("invalid status transition")
		return err
	}

	// Public lifecycle commands enforce rental closure under the project lock.
	// Legacy packlist presentation state is not authoritative physical custody.
	if err := s.projectRepo.UpdateStatus(ctx, id, tenantID, req.Status); err != nil {
		return fmt.Errorf("update project status: %w", err)
	}

	s.logger.Info().Str("project_id", id.String()).Str("status", req.Status).Msg("project status updated")
	return nil
}

func (s *ProjectService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if err := s.projectRepo.Delete(ctx, id, tenantID); err != nil {
		return fmt.Errorf("delete project: %w", err)
	}

	s.logger.Info().Str("project_id", id.String()).Msg("project deleted")
	return nil
}

func (s *ProjectService) Search(ctx context.Context, tenantID uuid.UUID, query string, page, perPage int) ([]*domain.Project, int64, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}

	items, total, err := s.projectRepo.Search(ctx, tenantID, query, page, perPage)
	if err != nil {
		return nil, 0, fmt.Errorf("search projects: %w", err)
	}
	return items, total, nil
}

func (s *ProjectService) GetByDateRange(ctx context.Context, tenantID uuid.UUID, start, end time.Time) ([]*domain.Project, error) {
	items, err := s.projectRepo.GetByDateRange(ctx, tenantID, start, end)
	if err != nil {
		return nil, fmt.Errorf("get projects by date range: %w", err)
	}
	return items, nil
}

// --- Project Equipment ---

func (s *ProjectService) AddEquipment(ctx context.Context, tenantID, projectID uuid.UUID, req AddProjectEquipmentRequest) (*domain.ProjectEquipment, error) {
	// Verify project exists and belongs to tenant
	if _, err := s.projectRepo.GetByID(ctx, projectID, tenantID); err != nil {
		return nil, fmt.Errorf("add equipment – verify project: %w", err)
	}

	if req.Quantity < 1 {
		req.Quantity = 1
	}

	pe := &domain.ProjectEquipment{
		ID:          uuid.New(),
		ProjectID:   projectID,
		EquipmentID: req.EquipmentID,
		Quantity:    req.Quantity,
		Status:      domain.PEStatusPlanned,
		Notes:       req.Notes,
		CreatedAt:   time.Now(),
	}

	if req.AllocatedFrom != nil {
		t, err := time.Parse("2006-01-02", *req.AllocatedFrom)
		if err != nil {
			return nil, fmt.Errorf("invalid allocated_from format: %w", err)
		}
		pe.AllocatedFrom = &t
	}
	if req.AllocatedUntil != nil {
		t, err := time.Parse("2006-01-02", *req.AllocatedUntil)
		if err != nil {
			return nil, fmt.Errorf("invalid allocated_until format: %w", err)
		}
		pe.AllocatedUntil = &t
	}

	if err := s.equipmentRepo.Add(ctx, pe); err != nil {
		// DB exclusion constraint catches overlapping equipment allocations
		if strings.Contains(err.Error(), "no_overlapping_equipment_allocation") {
			return nil, fmt.Errorf("equipment ist im gewählten Zeitraum bereits einem anderen Projekt zugewiesen")
		}
		return nil, fmt.Errorf("add project equipment: %w", err)
	}

	return pe, nil
}

func (s *ProjectService) RemoveEquipment(ctx context.Context, tenantID, id uuid.UUID) error {
	// Verify the equipment assignment belongs to a project owned by the tenant
	pe, err := s.equipmentRepo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("remove project equipment – fetch: %w", err)
	}
	if _, err := s.projectRepo.GetByID(ctx, pe.ProjectID, tenantID); err != nil {
		return fmt.Errorf("remove project equipment – verify tenant: %w", err)
	}

	if err := s.equipmentRepo.Remove(ctx, id); err != nil {
		return fmt.Errorf("remove project equipment: %w", err)
	}
	return nil
}

func (s *ProjectService) ListEquipment(ctx context.Context, tenantID, projectID uuid.UUID) ([]*domain.ProjectEquipment, error) {
	// Verify project belongs to tenant
	if _, err := s.projectRepo.GetByID(ctx, projectID, tenantID); err != nil {
		return nil, fmt.Errorf("list project equipment – verify project: %w", err)
	}

	items, err := s.equipmentRepo.ListByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list project equipment: %w", err)
	}
	return items, nil
}
