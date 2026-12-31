package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Instance status. "rejected" only exists on instances from older versions.
const (
	StatusActive    = "active"
	StatusCompleted = "completed"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"
)

// ValidStatus checks whether the given string is a valid instance status.
func ValidStatus(s string) bool {
	return s == StatusActive || s == StatusCompleted || s == StatusRejected || s == StatusCancelled
}

// Actions a user can perform, followed by entries only the service writes.
const (
	ActionComplete = "complete"
	ActionReopen   = "reopen"
	ActionCancel   = "cancel"

	ActionStarted      = "started"
	ActionNotified     = "notified"
	ActionNotifyFailed = "notify_failed"
)

// ReferenceProject is the only reference type the service can verify.
const ReferenceProject = "project"

const (
	// MaxSteps limits the length of a definition.
	MaxSteps      = 50
	maxTextLength = 2000
)

// Actor is the authenticated user a change is recorded for. ID and Role come
// from the verified token, never from the request body.
type Actor struct {
	ID   uuid.UUID
	Name string
	Role string
}

// WorkflowStep is one manual step. When it becomes due, the optional recipient
// gets an in-app notification and may complete the step (see Authorize).
type WorkflowStep struct {
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	NotifyUserID   *uuid.UUID `json:"notify_user_id,omitempty"`
	NotifyUserName string     `json:"notify_user_name,omitempty"`
}

// WorkflowDefinition is a reusable list of steps.
type WorkflowDefinition struct {
	ID            uuid.UUID      `json:"id"`
	TenantID      uuid.UUID      `json:"tenant_id"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Steps         []WorkflowStep `json:"steps"`
	IsActive      bool           `json:"is_active"`
	InstanceCount int            `json:"instance_count"`
	CreatedBy     *uuid.UUID     `json:"created_by,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

// Validate trims and checks the definition.
func (d *WorkflowDefinition) Validate() error {
	d.Name = strings.TrimSpace(d.Name)
	d.Description = strings.TrimSpace(d.Description)
	if d.Name == "" || utf8.RuneCountInString(d.Name) > 255 {
		return ErrMissingName
	}
	if utf8.RuneCountInString(d.Description) > maxTextLength {
		return ErrTextTooLong
	}
	if len(d.Steps) == 0 || len(d.Steps) > MaxSteps {
		return ErrInvalidSteps
	}
	for i := range d.Steps {
		step := &d.Steps[i]
		step.Name = strings.TrimSpace(step.Name)
		step.Description = strings.TrimSpace(step.Description)
		if step.Name == "" || utf8.RuneCountInString(step.Name) > 200 {
			return ErrInvalidSteps
		}
		if utf8.RuneCountInString(step.Description) > 1000 {
			return ErrTextTooLong
		}
	}
	return nil
}

// WorkflowInstance is a started workflow. Steps is a copy taken at the start;
// CurrentStep is the zero-based index of the next open step.
type WorkflowInstance struct {
	ID             uuid.UUID        `json:"id"`
	DefinitionID   uuid.UUID        `json:"definition_id"`
	DefinitionName string           `json:"definition_name"`
	TenantID       uuid.UUID        `json:"tenant_id"`
	ReferenceID    *uuid.UUID       `json:"reference_id,omitempty"`
	ReferenceType  string           `json:"reference_type"`
	ReferenceLabel string           `json:"reference_label"`
	Steps          []WorkflowStep   `json:"steps"`
	CurrentStep    int              `json:"current_step"`
	Status         string           `json:"status"`
	Revision       int              `json:"revision"`
	Notes          string           `json:"notes"`
	StartedBy      *uuid.UUID       `json:"started_by,omitempty"`
	StartedByName  string           `json:"started_by_name"`
	StartedAt      time.Time        `json:"started_at"`
	CompletedAt    *time.Time       `json:"completed_at,omitempty"`
	Actions        []WorkflowAction `json:"actions,omitempty"`
}

// WorkflowAction is one entry in the immutable history of an instance.
type WorkflowAction struct {
	ID              uuid.UUID  `json:"id"`
	Step            int        `json:"step"`
	Action          string     `json:"action"`
	PerformedBy     *uuid.UUID `json:"performed_by,omitempty"`
	PerformedByName string     `json:"performed_by_name"`
	Comment         string     `json:"comment"`
	CreatedAt       time.Time  `json:"created_at"`
}

// NewAction creates a history entry for the given step.
func NewAction(step int, action, comment string, actor Actor) *WorkflowAction {
	return &WorkflowAction{ID: uuid.New(), Step: step, Action: action, Comment: comment, PerformedBy: &actor.ID, PerformedByName: actor.Name}
}

// DueStep returns the step that is waiting to be done, or nil.
func (i *WorkflowInstance) DueStep() *WorkflowStep {
	if i.Status != StatusActive || i.CurrentStep >= len(i.Steps) {
		return nil
	}
	return &i.Steps[i.CurrentStep]
}

// Authorize decides who may act on a started workflow: admin and manager may do
// everything, a "user" may only complete the step that is due and assigned to
// them. Every other role, including "viewer", is read-only.
func (i *WorkflowInstance) Authorize(action string, actor Actor) error {
	switch actor.Role {
	case "admin", "manager":
		return nil
	case "user":
		step := i.DueStep()
		if action == ActionComplete && step != nil && step.NotifyUserID != nil && *step.NotifyUserID == actor.ID {
			return nil
		}
	}
	return ErrNotAssigned
}

// Apply performs a user action and returns its history entry.
func (i *WorkflowInstance) Apply(action, comment string, actor Actor, now time.Time) (*WorkflowAction, error) {
	comment = strings.TrimSpace(comment)
	if utf8.RuneCountInString(comment) > maxTextLength {
		return nil, ErrTextTooLong
	}
	step := i.CurrentStep
	switch action {
	case ActionComplete:
		if i.Status != StatusActive {
			return nil, ErrInstanceClosed
		}
		if i.CurrentStep < len(i.Steps) {
			i.CurrentStep++
		}
		if i.CurrentStep >= len(i.Steps) {
			i.Status, i.CompletedAt = StatusCompleted, &now
		}
	case ActionReopen:
		if i.Status != StatusActive && i.Status != StatusCompleted {
			return nil, ErrInstanceClosed
		}
		if i.CurrentStep == 0 {
			return nil, ErrNothingToReopen
		}
		i.CurrentStep--
		step = i.CurrentStep
		i.Status, i.CompletedAt = StatusActive, nil
	case ActionCancel:
		if i.Status != StatusActive {
			return nil, ErrInstanceClosed
		}
		i.Status, i.CompletedAt = StatusCancelled, &now
	default:
		return nil, ErrInvalidAction
	}
	return NewAction(step, action, comment, actor), nil
}
