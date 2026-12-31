package rental

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const (
	ClosePacking = "close_packing"
	OpenPacking  = "open_packing"
)

// PackingLifecycleCommand serializes packlist completion against preparation,
// bindings and allocation changes in the same inventory authority.
type PackingLifecycleCommand struct {
	OperationID uuid.UUID `json:"operation_id"`
	Action      string    `json:"action"`
	ProjectID   uuid.UUID `json:"project_id"`
	PacklistID  uuid.UUID `json:"packlist_id"`
}

type PackingLifecycleResult struct {
	OperationID uuid.UUID `json:"operation_id"`
	Action      string    `json:"action"`
	ProjectID   uuid.UUID `json:"project_id"`
	PacklistID  uuid.UUID `json:"packlist_id"`
	State       string    `json:"state"`
	Version     int64     `json:"version"`
	AcceptedAt  time.Time `json:"accepted_at"`
}

func (c *Client) ExecutePackingLifecycle(ctx context.Context, auth string, command PackingLifecycleCommand) (*PackingLifecycleResult, error) {
	var result PackingLifecycleResult
	if err := c.request(ctx, http.MethodPost, "/api/v1/rental/packing-lifecycle-commands", auth, command, &result); err != nil {
		return nil, err
	}
	expectedState := "closed"
	if command.Action == OpenPacking {
		expectedState = "open"
	}
	if (command.Action != OpenPacking && command.Action != ClosePacking) || result.OperationID == uuid.Nil || result.OperationID != command.OperationID ||
		result.Action != command.Action || result.ProjectID == uuid.Nil || result.ProjectID != command.ProjectID ||
		result.PacklistID == uuid.Nil || result.PacklistID != command.PacklistID || result.State != expectedState || result.Version < 1 || result.AcceptedAt.IsZero() {
		return nil, invalidResponse()
	}
	return &result, nil
}
