package application

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

// CreateInstanceRequest starts a workflow, either for a project (reference_type
// "project" with reference_id) or for a freely named occasion (reference_label).
type CreateInstanceRequest struct {
	DefinitionID   uuid.UUID  `json:"definition_id"`
	ReferenceType  string     `json:"reference_type"`
	ReferenceID    *uuid.UUID `json:"reference_id"`
	ReferenceLabel string     `json:"reference_label"`
	Notes          string     `json:"notes"`
}

// PerformActionRequest holds a user action on a workflow instance.
type PerformActionRequest struct {
	Action           string `json:"action"`
	Comment          string `json:"comment"`
	ExpectedRevision int    `json:"expected_revision"`
}

// InstanceService implements the use cases for started workflows.
type InstanceService struct {
	instRepo  domain.WorkflowInstanceRepository
	defRepo   domain.WorkflowDefinitionRepository
	directory domain.Directory
	notifier  domain.Notifier
	logger    zerolog.Logger
}

// NewInstanceService constructs a new InstanceService.
func NewInstanceService(
	instRepo domain.WorkflowInstanceRepository,
	defRepo domain.WorkflowDefinitionRepository,
	directory domain.Directory,
	notifier domain.Notifier,
	logger zerolog.Logger,
) *InstanceService {
	return &InstanceService{
		instRepo:  instRepo,
		defRepo:   defRepo,
		directory: directory,
		notifier:  notifier,
		logger:    logger.With().Str("service", "instance").Logger(),
	}
}

// Create starts a workflow with a copy of the definition's current steps.
func (s *InstanceService) Create(ctx context.Context, caller Caller, req CreateInstanceRequest) (*domain.WorkflowInstance, error) {
	inst := &domain.WorkflowInstance{
		ID: uuid.New(), TenantID: caller.TenantID, Status: domain.StatusActive, Revision: 1,
		Notes: strings.TrimSpace(req.Notes), StartedBy: &caller.Actor.ID, StartedByName: caller.Actor.Name,
	}
	if utf8.RuneCountInString(inst.Notes) > 2000 {
		return nil, domain.ErrTextTooLong
	}
	def, err := s.defRepo.GetByID(ctx, req.DefinitionID, caller.TenantID)
	if err != nil {
		return nil, logUnexpected(s.logger, err, caller.TenantID, "get definition for instance")
	}
	if !def.IsActive {
		return nil, domain.ErrDefinitionInactive
	}
	if len(def.Steps) == 0 {
		return nil, domain.ErrDefinitionEmpty
	}
	inst.DefinitionID, inst.DefinitionName, inst.Steps = def.ID, def.Name, def.Steps
	if err := s.resolveReference(ctx, caller, inst, req); err != nil {
		return nil, err
	}
	if err := s.instRepo.Create(ctx, inst, domain.NewAction(0, domain.ActionStarted, "", caller.Actor)); err != nil {
		return nil, logUnexpected(s.logger, err, caller.TenantID, "create instance")
	}
	s.notifyDueStep(ctx, caller, inst)
	return s.GetByID(ctx, inst.ID, caller.TenantID)
}

func (s *InstanceService) resolveReference(ctx context.Context, caller Caller, inst *domain.WorkflowInstance, req CreateInstanceRequest) error {
	label := strings.TrimSpace(req.ReferenceLabel)
	switch {
	case req.ReferenceType == "" && req.ReferenceID == nil:
		if utf8.RuneCountInString(label) > 255 {
			return domain.ErrTextTooLong
		}
		inst.ReferenceLabel = label
	case req.ReferenceType == domain.ReferenceProject && req.ReferenceID != nil && label == "":
		name, err := s.directory.ProjectName(ctx, caller.Authorization, caller.TenantID, *req.ReferenceID)
		if err != nil {
			return logUnexpected(s.logger, err, caller.TenantID, "resolve project")
		}
		inst.ReferenceType, inst.ReferenceID, inst.ReferenceLabel = req.ReferenceType, req.ReferenceID, name
	default:
		return domain.ErrInvalidReference
	}
	return nil
}

// GetByID returns a started workflow including its history.
func (s *InstanceService) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.WorkflowInstance, error) {
	inst, err := s.instRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, logUnexpected(s.logger, err, tenantID, "get instance")
	}
	return inst, nil
}

// List returns a filtered, paginated list of started workflows.
func (s *InstanceService) List(ctx context.Context, tenantID uuid.UUID, filter domain.InstanceFilter) ([]*domain.WorkflowInstance, int64, error) {
	if filter.Status != nil && !domain.ValidStatus(*filter.Status) {
		return nil, 0, domain.ErrInvalidStatus
	}
	filter.Page, filter.PerPage = pageDefaults(filter.Page, filter.PerPage)
	items, total, err := s.instRepo.List(ctx, tenantID, filter)
	if err != nil {
		return nil, 0, logUnexpected(s.logger, err, tenantID, "list instances")
	}
	return items, total, nil
}

// PerformAction completes or reopens a step or cancels the workflow. The state
// and its history entry are stored together; the recipient of a step that has
// become due is notified afterwards.
func (s *InstanceService) PerformAction(ctx context.Context, caller Caller, instanceID uuid.UUID, req PerformActionRequest) (*domain.WorkflowInstance, error) {
	inst, err := s.GetByID(ctx, instanceID, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if inst.Revision != req.ExpectedRevision {
		return nil, domain.ErrRevisionConflict
	}
	// The revision is checked first: Update repeats that check, so the step
	// authorized here is exactly the one that gets completed.
	if err := inst.Authorize(req.Action, caller.Actor); err != nil {
		return nil, err
	}
	action, err := inst.Apply(req.Action, req.Comment, caller.Actor, time.Now())
	if err != nil {
		return nil, err
	}
	if err := s.instRepo.Update(ctx, inst, action); err != nil {
		return nil, logUnexpected(s.logger, err, caller.TenantID, "perform action")
	}
	if req.Action == domain.ActionComplete {
		s.notifyDueStep(ctx, caller, inst)
	}
	return s.GetByID(ctx, instanceID, caller.TenantID)
}

// NotifyAgain repeats the notification for the current step on user request.
func (s *InstanceService) NotifyAgain(ctx context.Context, caller Caller, instanceID uuid.UUID) (*domain.WorkflowInstance, error) {
	inst, err := s.GetByID(ctx, instanceID, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if inst.Status != domain.StatusActive {
		return nil, domain.ErrInstanceClosed
	}
	if step := inst.DueStep(); step == nil || step.NotifyUserID == nil {
		return nil, domain.ErrNoRecipient
	}
	s.notifyDueStep(ctx, caller, inst)
	return s.GetByID(ctx, instanceID, caller.TenantID)
}

// notifyDueStep never fails the caller: the workflow state is already stored.
// The history shows whether the notification service confirmed the message.
func (s *InstanceService) notifyDueStep(ctx context.Context, caller Caller, inst *domain.WorkflowInstance) {
	step := inst.DueStep()
	if step == nil || step.NotifyUserID == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()

	message := fmt.Sprintf("Schritt %d von %d: %s", inst.CurrentStep+1, len(inst.Steps), step.Name)
	if inst.ReferenceLabel != "" {
		message += " (" + inst.ReferenceLabel + ")"
	}
	result := domain.ActionNotified
	if err := s.notifier.Notify(ctx, caller.Authorization, domain.Notification{
		UserID: *step.NotifyUserID, Title: inst.DefinitionName, Message: message, InstanceID: inst.ID,
	}); err != nil {
		s.logger.Warn().Err(err).Str("instance_id", inst.ID.String()).Msg("workflow notification failed")
		result = domain.ActionNotifyFailed
	}
	entry := domain.NewAction(inst.CurrentStep, result, step.NotifyUserName, caller.Actor)
	if err := s.instRepo.AddAction(ctx, inst.ID, inst.TenantID, entry); err != nil {
		s.logger.Error().Err(err).Str("instance_id", inst.ID.String()).Msg("failed to record notification result")
	}
}
