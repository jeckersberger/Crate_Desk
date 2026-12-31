package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

// StepInput is one step as entered by the user.
type StepInput struct {
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	NotifyUserID *uuid.UUID `json:"notify_user_id"`
}

// CreateDefinitionRequest holds the data for creating a workflow definition.
type CreateDefinitionRequest struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Steps       []StepInput `json:"steps"`
}

// UpdateDefinitionRequest changes the given fields of a workflow definition.
type UpdateDefinitionRequest struct {
	Name        *string      `json:"name"`
	Description *string      `json:"description"`
	Steps       *[]StepInput `json:"steps"`
	IsActive    *bool        `json:"is_active"`
}

// DefinitionService implements the use cases for workflow definitions.
type DefinitionService struct {
	defRepo   domain.WorkflowDefinitionRepository
	directory domain.Directory
	logger    zerolog.Logger
}

// NewDefinitionService constructs a new DefinitionService.
func NewDefinitionService(defRepo domain.WorkflowDefinitionRepository, directory domain.Directory, logger zerolog.Logger) *DefinitionService {
	return &DefinitionService{
		defRepo:   defRepo,
		directory: directory,
		logger:    logger.With().Str("service", "definition").Logger(),
	}
}

// Create creates a new workflow definition.
func (s *DefinitionService) Create(ctx context.Context, caller Caller, req CreateDefinitionRequest) (*domain.WorkflowDefinition, error) {
	def := newDefinition(caller, req.Name, req.Description)
	var err error
	if def.Steps, err = s.resolveSteps(ctx, caller, req.Steps); err != nil {
		return nil, err
	}
	return s.store(ctx, def)
}

// CreateFromTemplate copies a built-in template in the language of the user into an editable definition.
func (s *DefinitionService) CreateFromTemplate(ctx context.Context, caller Caller, templateName, code string) (*domain.WorkflowDefinition, error) {
	for _, template := range GetDefaultTemplates() {
		name := language.Translate(code, template.Name)
		if template.Name != templateName && name != templateName {
			continue
		}
		def := newDefinition(caller, name, language.Translate(code, template.Description))
		def.Steps = template.Steps
		for i := range def.Steps {
			def.Steps[i].Name = language.Translate(code, def.Steps[i].Name)
			def.Steps[i].Description = language.Translate(code, def.Steps[i].Description)
		}
		return s.store(ctx, def)
	}
	return nil, domain.ErrTemplateNotFound
}

// ListTemplates returns all built-in templates.
func (s *DefinitionService) ListTemplates() []WorkflowTemplate {
	return GetDefaultTemplates()
}

// GetByID returns a single workflow definition.
func (s *DefinitionService) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.WorkflowDefinition, error) {
	def, err := s.defRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, logUnexpected(s.logger, err, tenantID, "get definition")
	}
	return def, nil
}

// List returns a paginated list of workflow definitions for a tenant.
func (s *DefinitionService) List(ctx context.Context, tenantID uuid.UUID, filter domain.DefinitionFilter) ([]*domain.WorkflowDefinition, int64, error) {
	filter.Page, filter.PerPage = pageDefaults(filter.Page, filter.PerPage)
	items, total, err := s.defRepo.List(ctx, tenantID, filter)
	if err != nil {
		return nil, 0, logUnexpected(s.logger, err, tenantID, "list definitions")
	}
	return items, total, nil
}

// Update changes a definition. Instances already started keep their own steps.
func (s *DefinitionService) Update(ctx context.Context, caller Caller, id uuid.UUID, req UpdateDefinitionRequest) (*domain.WorkflowDefinition, error) {
	def, err := s.GetByID(ctx, id, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if req.IsActive != nil {
		def.IsActive = *req.IsActive
	}
	if req.Name != nil || req.Description != nil || req.Steps != nil {
		if req.Name != nil {
			def.Name = *req.Name
		}
		if req.Description != nil {
			def.Description = *req.Description
		}
		if req.Steps != nil {
			if def.Steps, err = s.resolveSteps(ctx, caller, *req.Steps); err != nil {
				return nil, err
			}
		}
		if err := def.Validate(); err != nil {
			return nil, err
		}
	}
	if err := s.defRepo.Update(ctx, def); err != nil {
		return nil, logUnexpected(s.logger, err, caller.TenantID, "update definition")
	}
	return def, nil
}

func newDefinition(caller Caller, name, description string) *domain.WorkflowDefinition {
	return &domain.WorkflowDefinition{
		ID: uuid.New(), TenantID: caller.TenantID, Name: name, Description: description,
		IsActive: true, CreatedBy: &caller.Actor.ID,
	}
}

func (s *DefinitionService) store(ctx context.Context, def *domain.WorkflowDefinition) (*domain.WorkflowDefinition, error) {
	if err := def.Validate(); err != nil {
		return nil, err
	}
	if err := s.defRepo.Create(ctx, def); err != nil {
		return nil, logUnexpected(s.logger, err, def.TenantID, "create definition")
	}
	return def, nil
}

// resolveSteps looks up every recipient once and keeps the name for display.
func (s *DefinitionService) resolveSteps(ctx context.Context, caller Caller, inputs []StepInput) ([]domain.WorkflowStep, error) {
	if len(inputs) > domain.MaxSteps {
		return nil, domain.ErrInvalidSteps
	}
	names := map[uuid.UUID]string{}
	steps := make([]domain.WorkflowStep, 0, len(inputs))
	for _, input := range inputs {
		step := domain.WorkflowStep{Name: input.Name, Description: input.Description}
		if input.NotifyUserID != nil {
			name, known := names[*input.NotifyUserID]
			if !known {
				var err error
				if name, err = s.directory.UserName(ctx, caller.Authorization, caller.TenantID, *input.NotifyUserID); err != nil {
					return nil, logUnexpected(s.logger, err, caller.TenantID, "resolve recipient")
				}
				names[*input.NotifyUserID] = name
			}
			step.NotifyUserID, step.NotifyUserName = input.NotifyUserID, name
		}
		steps = append(steps, step)
	}
	return steps, nil
}
