package rental

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const (
	CloseProject = "close_project"
	OpenProject  = "open_project"
)

// ProjectCommand controls whether new material commitments or handovers are
// allowed. Project names, commercial status and dates remain project-owned.
type ProjectCommand struct {
	OperationID uuid.UUID `json:"operation_id"`
	ProjectID   uuid.UUID `json:"project_id"`
	Action      string    `json:"action"`
}

type ProjectResult struct {
	OperationID uuid.UUID `json:"operation_id"`
	ProjectID   uuid.UUID `json:"project_id"`
	Action      string    `json:"action"`
	State       string    `json:"state"`
	AcceptedAt  time.Time `json:"accepted_at"`
}

func (c *Client) ExecuteProject(ctx context.Context, authorization string, command ProjectCommand) (*ProjectResult, error) {
	var result ProjectResult
	if err := c.request(ctx, http.MethodPost, "/api/v1/rental/project-commands", authorization, command, &result); err != nil {
		return nil, err
	}
	expectedState := "closed"
	if command.Action == OpenProject {
		expectedState = "open"
	}
	if result.OperationID != command.OperationID || result.OperationID == uuid.Nil ||
		result.ProjectID != command.ProjectID || result.ProjectID == uuid.Nil ||
		result.Action != command.Action || result.State != expectedState || result.AcceptedAt.IsZero() {
		return nil, invalidResponse()
	}
	return &result, nil
}
