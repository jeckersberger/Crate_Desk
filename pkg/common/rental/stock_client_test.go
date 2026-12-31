package rental

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStockClientValidatesReceiptsAndForwardsBearer(t *testing.T) {
	equipment, op, actor := uuid.New(), uuid.New(), uuid.New()
	rev := int64(4)
	total, available, blocked := 3, 2, 1
	condition, state := "operational", "ready"
	command := StockCommand{OperationID: op, Action: ReconcileStock, ExpectedRevision: &rev, Reason: "Count verified", QuantityTotal: &total, QuantityAvailable: &available, QuantityBlocked: &blocked, Condition: &condition, ServiceState: &state}
	before := StockSnapshot{EquipmentID: equipment, StockRevision: 4, QuantityTotal: 3, QuantityAvailable: 3, IsActive: true, Condition: "operational", Status: "available", Conflicts: []StockConflict{}}
	after := before
	after.StockRevision = 5
	after.QuantityAvailable = 2
	after.QuantityBlocked = 1
	receipt := StockResult{OperationID: op, Action: ReconcileStock, Reason: command.Reason, ActorID: actor, AcceptedAt: time.Now(), Before: before, After: after}
	served := receipt
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer session" {
			t.Error("bearer missing")
		}
		if r.URL.Path != "/api/v1/equipment/"+equipment.String()+"/stock-commands" {
			t.Error("wrong route")
		}
		json.NewEncoder(w).Encode(map[string]any{"data": served})
	}))
	defer server.Close()
	client := NewClient(server.URL)
	if _, err := client.ExecuteStock(context.Background(), "Bearer session", equipment, command); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*StockResult){"revision": func(r *StockResult) { r.After.StockRevision++ }, "identity": func(r *StockResult) { r.OperationID = uuid.New() }, "quantity": func(r *StockResult) { r.After.QuantityAvailable++ }, "condition": func(r *StockResult) { r.After.Condition = "damaged" }, "status": func(r *StockResult) { r.After.Status = "retired" }, "active": func(r *StockResult) { r.After.IsActive = false }, "custody": func(r *StockResult) { r.After.QuantityOutstanding = 1; r.After.QuantityAvailable = 1 }} {
		t.Run(name, func(t *testing.T) {
			served = receipt
			mutate(&served)
			if _, err := client.ExecuteStock(context.Background(), "Bearer session", equipment, command); err == nil {
				t.Fatal("invalid ACK accepted")
			}
		})
	}
}
func TestStockClientSnapshotAndHistoryScopes(t *testing.T) {
	equipment := uuid.New()
	wrong := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/equipment/"+equipment.String()+"/stock-history" {
			json.NewEncoder(w).Encode(map[string]any{"data": []StockHistoryEntry{}})
			return
		}
		id := equipment
		if wrong {
			id = uuid.New()
		}
		json.NewEncoder(w).Encode(map[string]any{"data": StockSnapshot{EquipmentID: id, Conflicts: []StockConflict{}}})
	}))
	defer server.Close()
	client := NewClient(server.URL)
	if _, err := client.Stock(context.Background(), "Bearer token", equipment); err != nil {
		t.Fatal(err)
	}
	if entries, err := client.StockHistory(context.Background(), "Bearer token", equipment); err != nil || entries == nil {
		t.Fatal("history empty array invalid")
	}
	wrong = true
	if _, err := client.Stock(context.Background(), "Bearer token", equipment); err == nil {
		t.Fatal("foreign snapshot accepted")
	}
}

func TestStockClientPreservesTransferCustodyAndLegacyZero(t *testing.T) {
	var legacy StockSnapshot
	if err := json.Unmarshal([]byte(`{"quantity_total":3,"quantity_available":3}`), &legacy); err != nil || legacy.QuantityInTransit != 0 {
		t.Fatal("historical snapshot without transit is incompatible")
	}
	equipment := uuid.New()
	revision := int64(5)
	total, available, blocked := 4, 0, 0
	condition, state := "operational", "ready"
	command := StockCommand{OperationID: uuid.New(), Action: ReconcileStock, ExpectedRevision: &revision, Reason: "Verified", QuantityTotal: &total, QuantityAvailable: &available, QuantityBlocked: &blocked, Condition: &condition, ServiceState: &state}
	before := StockSnapshot{EquipmentID: equipment, StockRevision: revision, QuantityTotal: 4, QuantityInTransit: 4, Status: "in_transit", Condition: condition, IsActive: true, Conflicts: []StockConflict{}}
	after := before
	after.StockRevision++
	served := StockResult{OperationID: command.OperationID, Action: command.Action, Reason: command.Reason, ActorID: uuid.New(), AcceptedAt: time.Now(), Before: before, After: after}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": served})
	}))
	defer server.Close()
	client := NewClient(server.URL)
	if _, err := client.ExecuteStock(context.Background(), "Bearer test", equipment, command); err != nil {
		t.Fatal(err)
	}
	served.Before.QuantityInTransit = 3
	if _, err := client.ExecuteStock(context.Background(), "Bearer test", equipment, command); err == nil {
		t.Fatal("reconcile changed transfer custody")
	}
}
