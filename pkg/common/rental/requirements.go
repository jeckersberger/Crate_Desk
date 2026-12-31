package rental

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
)

const (
	RequirementReservation = "reservation"
	RequirementPacklist    = "packlist"
	RequirementPending     = "pending"
	RequirementConfirmed   = "confirmed"
	RequirementCancelled   = "cancelled"
)

// RequirementCommand sets a named material requirement. Pending demand consumes
// no capacity; confirmation owns a distinct allocation with its own interval.
// Existing reservation/item IDs remain stable through explicit reconciliation.
type RequirementCommand struct {
	OperationID      uuid.UUID `json:"operation_id"`
	RequirementID    uuid.UUID `json:"requirement_id"`
	ProjectID        uuid.UUID `json:"project_id"`
	EquipmentID      uuid.UUID `json:"equipment_id"`
	Kind             string    `json:"kind"`
	Quantity         int       `json:"quantity"`
	StartsAt         time.Time `json:"starts_at"`
	EndsAt           time.Time `json:"ends_at"`
	Status           string    `json:"status"`
	ExpectedRevision int64     `json:"expected_revision"`
}

type Requirement struct {
	ID           uuid.UUID  `json:"id"`
	ProjectID    uuid.UUID  `json:"project_id"`
	EquipmentID  uuid.UUID  `json:"equipment_id"`
	Kind         string     `json:"kind"`
	Quantity     int        `json:"quantity"`
	StartsAt     time.Time  `json:"starts_at"`
	EndsAt       time.Time  `json:"ends_at"`
	Status       string     `json:"status"`
	Revision     int64      `json:"revision"`
	AllocationID *uuid.UUID `json:"allocation_id,omitempty"`
}

type RequirementResult struct {
	OperationID uuid.UUID   `json:"operation_id"`
	Requirement Requirement `json:"requirement"`
	AcceptedAt  time.Time   `json:"accepted_at"`
}

func (c *Client) ExecuteRequirement(ctx context.Context, authorization string, command RequirementCommand) (*RequirementResult, error) {
	var result RequirementResult
	if err := c.request(ctx, http.MethodPost, "/api/v1/rental/requirement-commands", authorization, command, &result); err != nil {
		return nil, err
	}
	r := result.Requirement
	if result.OperationID != command.OperationID || result.OperationID == uuid.Nil || result.AcceptedAt.IsZero() ||
		r.ID != command.RequirementID || r.ID == uuid.Nil || r.ProjectID != command.ProjectID || r.EquipmentID != command.EquipmentID ||
		r.Kind != command.Kind || r.Status != command.Status || r.Quantity != command.Quantity ||
		!r.StartsAt.Equal(command.StartsAt) || !r.EndsAt.Equal(command.EndsAt) || r.Revision != command.ExpectedRevision+1 ||
		(r.Status == RequirementConfirmed && (r.AllocationID == nil || *r.AllocationID == uuid.Nil)) {
		return nil, invalidResponse()
	}
	return &result, nil
}

func (c *Client) ListRequirements(ctx context.Context, authorization string, projectID, equipmentID *uuid.UUID) ([]Requirement, error) {
	values := url.Values{}
	if projectID != nil {
		values.Set("project_id", projectID.String())
	}
	if equipmentID != nil {
		values.Set("equipment_id", equipmentID.String())
	}
	var result []Requirement
	if err := c.request(ctx, http.MethodGet, "/api/v1/rental/requirements?"+values.Encode(), authorization, nil, &result); err != nil {
		return nil, err
	}
	for _, r := range result {
		if r.ID == uuid.Nil || r.ProjectID == uuid.Nil || r.EquipmentID == uuid.Nil || r.Quantity <= 0 || r.Revision <= 0 || r.StartsAt.IsZero() ||
			(r.Kind != RequirementReservation && r.Kind != RequirementPacklist) ||
			(r.Status != RequirementPending && r.Status != RequirementConfirmed && r.Status != RequirementCancelled) ||
			(r.Status == RequirementConfirmed && (r.AllocationID == nil || *r.AllocationID == uuid.Nil)) ||
			!r.EndsAt.After(r.StartsAt) || (projectID != nil && r.ProjectID != *projectID) || (equipmentID != nil && r.EquipmentID != *equipmentID) {
			return nil, invalidResponse()
		}
	}
	return result, nil
}
