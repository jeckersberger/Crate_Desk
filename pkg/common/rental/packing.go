package rental

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
)

const (
	BindPacking   = "bind"
	SetPacked     = "set_packed"
	UnbindPacking = "unbind"
)

// PackingCommand prepares an existing allocation without reserving it again.
// QuantityPacked is a cumulative prepared quantity, including issued material.
type PackingCommand struct {
	OperationID      uuid.UUID `json:"operation_id"`
	Action           string    `json:"action"`
	ItemID           uuid.UUID `json:"item_id"`
	PacklistID       uuid.UUID `json:"packlist_id"`
	ProjectID        uuid.UUID `json:"project_id"`
	AllocationID     uuid.UUID `json:"allocation_id"`
	QuantityPacked   int       `json:"quantity_packed"`
	ExpectedRevision int64     `json:"expected_revision"`
}

// Active lines expose current physical allocation counters. Removed lines keep
// their removal snapshot, so reusing an allocation cannot rewrite old history.
type PackingLine struct {
	ID             uuid.UUID  `json:"id"`
	PacklistID     uuid.UUID  `json:"packlist_id"`
	ProjectID      uuid.UUID  `json:"project_id"`
	EquipmentID    uuid.UUID  `json:"equipment_id"`
	AllocationID   uuid.UUID  `json:"allocation_id"`
	QuantityPacked int        `json:"quantity_packed"`
	Revision       int64      `json:"revision"`
	Status         string     `json:"status"`
	Allocation     Allocation `json:"allocation"`
}

type PackingResult struct {
	OperationID uuid.UUID   `json:"operation_id"`
	Action      string      `json:"action"`
	Packing     PackingLine `json:"packing"`
	AcceptedAt  time.Time   `json:"accepted_at"`
}

func validPackingLine(p PackingLine) bool {
	a := p.Allocation
	if p.ID == uuid.Nil || p.PacklistID == uuid.Nil || p.ProjectID == uuid.Nil || p.EquipmentID == uuid.Nil || p.AllocationID == uuid.Nil ||
		p.Revision < 1 || (p.Status != "active" && p.Status != "removed") ||
		a.ID != p.AllocationID || a.ProjectID != p.ProjectID || a.EquipmentID != p.EquipmentID ||
		a.Quantity <= 0 || a.CheckedOut < 0 || a.CheckedOut > a.Quantity || a.Returned < 0 || a.ReturnedDamaged < 0 || a.Outstanding < 0 ||
		a.Returned > a.CheckedOut || a.ReturnedDamaged > a.CheckedOut-a.Returned || a.Outstanding != a.CheckedOut-a.Returned-a.ReturnedDamaged ||
		p.QuantityPacked < a.CheckedOut || p.QuantityPacked > a.Quantity {
		return false
	}
	return p.Status != "removed" || p.QuantityPacked == 0 && a.CheckedOut == 0
}

func (c *Client) ExecutePacking(ctx context.Context, auth string, command PackingCommand) (*PackingResult, error) {
	var result PackingResult
	if err := c.request(ctx, http.MethodPost, "/api/v1/rental/packing-commands", auth, command, &result); err != nil {
		return nil, err
	}
	p := result.Packing
	if !validPackingLine(p) || result.OperationID != command.OperationID || result.OperationID == uuid.Nil || result.Action != command.Action || result.AcceptedAt.IsZero() ||
		p.ID != command.ItemID || p.PacklistID != command.PacklistID || p.ProjectID != command.ProjectID || p.AllocationID != command.AllocationID || p.Revision != command.ExpectedRevision+1 {
		return nil, invalidResponse()
	}
	switch command.Action {
	case BindPacking:
		if p.Status != "active" || p.QuantityPacked != p.Allocation.CheckedOut {
			return nil, invalidResponse()
		}
	case SetPacked:
		if p.Status != "active" || p.QuantityPacked != command.QuantityPacked {
			return nil, invalidResponse()
		}
	case UnbindPacking:
		if p.Status != "removed" {
			return nil, invalidResponse()
		}
	default:
		return nil, invalidResponse()
	}
	return &result, nil
}

// Removed lines are included for durable operation recovery. Normal presentation
// can omit them after correlating locally journaled IDs with the authority.
func (c *Client) ListPacking(ctx context.Context, auth string, projectID, packlistID uuid.UUID) ([]PackingLine, error) {
	query := url.Values{"project_id": {projectID.String()}, "packlist_id": {packlistID.String()}}
	var result []PackingLine
	if err := c.request(ctx, http.MethodGet, "/api/v1/rental/packing?"+query.Encode(), auth, nil, &result); err != nil {
		return nil, err
	}
	seen := make(map[uuid.UUID]bool, len(result))
	for _, item := range result {
		if !validPackingLine(item) || item.ProjectID != projectID || item.PacklistID != packlistID || seen[item.ID] {
			return nil, invalidResponse()
		}
		seen[item.ID] = true
	}
	return result, nil
}
