package domain

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrChecklistChanged means another user saved the checklist in the meantime.
var ErrChecklistChanged = errors.New("project checklist changed")

type ChecklistItem struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// ProjectChecklist is the shared to-do list of one project.
type ProjectChecklist struct {
	ProjectID uuid.UUID       `json:"project_id"`
	Items     []ChecklistItem `json:"items"`
	Revision  int64           `json:"revision"`
}

type ProjectChecklistRepository interface {
	GetChecklist(ctx context.Context, tenant, project uuid.UUID) (*ProjectChecklist, error)
	// SaveChecklist replaces the list only if it still has the expected revision.
	SaveChecklist(ctx context.Context, tenant, user, project uuid.UUID, expected int64, items []ChecklistItem) (*ProjectChecklist, error)
}
