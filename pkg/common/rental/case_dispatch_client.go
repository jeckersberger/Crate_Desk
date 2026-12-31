package rental

import (
	"context"
	"github.com/google/uuid"
	"net/http"
)

// ExecuteCaseDispatch forwards the whole group to the inventory authority once.
// Its caller must retry this exact command after any uncertain network outcome.
func (c *Client) ExecuteCaseDispatch(ctx context.Context, auth string, id uuid.UUID, command CaseDispatchCommand) (*CaseDispatchReceipt, error) {
	var result CaseDispatchReceipt
	if err := c.requestWithLimit(ctx, http.MethodPost, "/api/v1/flightcase-dispatches/"+id.String()+"/commands", auth, command, &result, 16<<20); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) ResolveCaseDispatch(ctx context.Context, auth string, operation uuid.UUID, command CaseDispatchResolve) (*CaseDispatchResolution, error) {
	var result CaseDispatchResolution
	if err := c.requestWithLimit(ctx, http.MethodPost, "/api/v1/flightcase-dispatches/operations/"+operation.String()+"/resolve", auth, command, &result, 16<<20); err != nil {
		return nil, err
	}
	return &result, nil
}
