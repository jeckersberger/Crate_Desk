package domain

import (
	"context"

	"github.com/google/uuid"
)

// DefinitionFilter holds optional criteria for listing workflow definitions.
type DefinitionFilter struct {
	Page    int
	PerPage int
}

// InstanceFilter holds optional criteria for listing workflow instances.
type InstanceFilter struct {
	DefinitionID *uuid.UUID
	ReferenceID  *uuid.UUID
	Status       *string
	Page         int
	PerPage      int
}

// WorkflowDefinitionRepository persists workflow definitions.
type WorkflowDefinitionRepository interface {
	Create(ctx context.Context, def *WorkflowDefinition) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*WorkflowDefinition, error)
	List(ctx context.Context, tenantID uuid.UUID, filter DefinitionFilter) ([]*WorkflowDefinition, int64, error)
	Update(ctx context.Context, def *WorkflowDefinition) error
}

// WorkflowInstanceRepository persists workflow instances with their history.
type WorkflowInstanceRepository interface {
	// Create stores the instance and its first history entry atomically.
	Create(ctx context.Context, inst *WorkflowInstance, action *WorkflowAction) error
	// GetByID returns the instance including its history.
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*WorkflowInstance, error)
	List(ctx context.Context, tenantID uuid.UUID, filter InstanceFilter) ([]*WorkflowInstance, int64, error)
	// Update stores the new state together with its history entry if the instance
	// still has the revision it was read with, else it returns ErrRevisionConflict.
	Update(ctx context.Context, inst *WorkflowInstance, action *WorkflowAction) error
	// AddAction appends a history entry without changing the instance.
	AddAction(ctx context.Context, instanceID uuid.UUID, tenantID uuid.UUID, action *WorkflowAction) error
}

// Directory resolves records of the caller's tenant in other services.
type Directory interface {
	// ProjectName returns ErrProjectNotFound for unknown and foreign projects.
	ProjectName(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error)
	// UserName returns ErrRecipientNotFound for unknown, foreign and inactive users.
	UserName(ctx context.Context, authorization string, tenantID, userID uuid.UUID) (string, error)
}

// Notification is an in-app message for one user.
type Notification struct {
	UserID     uuid.UUID
	Title      string
	Message    string
	InstanceID uuid.UUID
}

// Notifier delivers in-app notifications. A nil error means the notification
// service has confirmed storing the message.
type Notifier interface {
	Notify(ctx context.Context, authorization string, notification Notification) error
}
