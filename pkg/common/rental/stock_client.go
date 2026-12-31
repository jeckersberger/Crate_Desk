package rental

import (
	"context"
	"github.com/google/uuid"
	"net/http"
)

func (c *Client) Stock(ctx context.Context, auth string, equipment uuid.UUID) (*StockSnapshot, error) {
	var result StockSnapshot
	if err := c.request(ctx, http.MethodGet, "/api/v1/equipment/"+equipment.String()+"/stock", auth, nil, &result); err != nil {
		return nil, err
	}
	if result.EquipmentID != equipment || equipment == uuid.Nil || result.StockRevision < 0 || result.Conflicts == nil {
		return nil, invalidResponse()
	}
	return &result, nil
}
func (c *Client) ExecuteStock(ctx context.Context, auth string, equipment uuid.UUID, command StockCommand) (*StockResult, error) {
	var result StockResult
	if err := c.request(ctx, http.MethodPost, "/api/v1/equipment/"+equipment.String()+"/stock-commands", auth, command, &result); err != nil {
		return nil, err
	}
	if command.ExpectedRevision == nil || result.OperationID == uuid.Nil || result.OperationID != command.OperationID || result.Action != command.Action || result.Reason != command.Reason || result.ActorID == uuid.Nil || result.AcceptedAt.IsZero() || result.Before.EquipmentID != equipment || result.After.EquipmentID != equipment || result.Before.StockRevision != *command.ExpectedRevision || result.After.StockRevision != *command.ExpectedRevision+1 || result.After.QuantityTotal != result.After.QuantityAvailable+result.After.QuantityBlocked+result.After.QuantityOutstanding+result.After.QuantityInTransit || result.After.QuantityTotal < 0 || result.After.QuantityAvailable < 0 || result.After.QuantityBlocked < 0 || result.After.QuantityInTransit < 0 || result.After.QuantityInTransit != result.Before.QuantityInTransit || result.After.QuantityOutstanding != result.Before.QuantityOutstanding || result.After.Conflicts == nil || result.After.IsActive != result.Before.IsActive || result.After.PreparedRemaining != result.Before.PreparedRemaining || result.After.ReconciliationRequired {
		return nil, invalidResponse()
	}
	expectedStatus := stockResponseStatus(result.After)
	switch command.Action {
	case ReconcileStock:
		if command.QuantityTotal == nil || command.QuantityAvailable == nil || command.QuantityBlocked == nil || command.Condition == nil || command.ServiceState == nil || result.After.QuantityTotal != int64(*command.QuantityTotal) || result.After.QuantityAvailable != int64(*command.QuantityAvailable) || result.After.QuantityBlocked != int64(*command.QuantityBlocked) || result.After.Condition != *command.Condition {
			return nil, invalidResponse()
		}
		if *command.ServiceState == "maintenance" {
			expectedStatus = "in_maintenance"
		} else if *command.ServiceState == "retired" {
			expectedStatus = "retired"
		} else if *command.ServiceState != "ready" {
			return nil, invalidResponse()
		}
	case ReleaseRepaired:
		if command.Quantity == nil || *command.Quantity <= 0 || !result.Before.IsActive || result.Before.ReconciliationRequired || result.Before.Status == "in_maintenance" || result.Before.Status == "retired" || (result.Before.Condition != "operational" && result.Before.Condition != "good" && result.Before.Condition != "fair") || result.After.QuantityTotal != result.Before.QuantityTotal || result.After.QuantityAvailable != result.Before.QuantityAvailable+int64(*command.Quantity) || result.After.QuantityBlocked != result.Before.QuantityBlocked-int64(*command.Quantity) || result.After.Condition != result.Before.Condition {
			return nil, invalidResponse()
		}
	default:
		return nil, invalidResponse()
	}
	if result.After.Status != expectedStatus {
		return nil, invalidResponse()
	}
	return &result, nil
}
func (c *Client) StockHistory(ctx context.Context, auth string, equipment uuid.UUID) ([]StockHistoryEntry, error) {
	var entries []StockHistoryEntry
	if err := c.request(ctx, http.MethodGet, "/api/v1/equipment/"+equipment.String()+"/stock-history", auth, nil, &entries); err != nil {
		return nil, err
	}
	if entries == nil || len(entries) > 50 {
		return nil, invalidResponse()
	}
	for _, e := range entries {
		if e.ActorID == uuid.Nil || e.ActorID != e.Result.ActorID || e.Reason != e.Result.Reason || e.Result.OperationID == uuid.Nil || e.Result.Before.EquipmentID != equipment || e.Result.After.EquipmentID != equipment || e.Result.AcceptedAt.IsZero() {
			return nil, invalidResponse()
		}
	}
	return entries, nil
}

func stockResponseStatus(s StockSnapshot) string {
	if s.QuantityAvailable > 0 || s.QuantityTotal == 0 {
		return "available"
	}
	if s.QuantityBlocked == s.QuantityTotal {
		return "damaged"
	}
	if s.QuantityOutstanding > 0 {
		return "checked_out"
	}
	if s.QuantityInTransit > 0 {
		return "in_transit"
	}
	return "damaged"
}
