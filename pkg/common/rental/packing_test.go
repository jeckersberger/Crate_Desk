package rental

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

func packingFixture(action string) (PackingCommand, PackingResult) {
	c := PackingCommand{OperationID: uuid.New(), Action: action, ItemID: uuid.New(), PacklistID: uuid.New(), ProjectID: uuid.New(), AllocationID: uuid.New(), ExpectedRevision: 2, QuantityPacked: 4}
	p := PackingLine{ID: c.ItemID, PacklistID: c.PacklistID, ProjectID: c.ProjectID, AllocationID: c.AllocationID, EquipmentID: uuid.New(), QuantityPacked: c.QuantityPacked, Revision: 3, Status: "active"}
	p.Allocation = Allocation{ID: p.AllocationID, ProjectID: p.ProjectID, EquipmentID: p.EquipmentID, Quantity: 5, CheckedOut: 2, Returned: 1, Outstanding: 1}
	if action == BindPacking {
		c.ExpectedRevision = 0
		c.QuantityPacked = 0
		p.Revision = 1
		p.QuantityPacked = p.Allocation.CheckedOut
	}
	if action == UnbindPacking {
		c.QuantityPacked, p.QuantityPacked = 0, 0
		p.Allocation.CheckedOut, p.Allocation.Returned, p.Allocation.Outstanding = 0, 0, 0
		p.Status = "removed"
	}
	return c, PackingResult{OperationID: c.OperationID, Action: c.Action, Packing: p, AcceptedAt: time.Now().UTC()}
}

func TestPackingClientRejectsUnrelatedOrImpossibleAcknowledgement(t *testing.T) {
	cases := map[string]func(*PackingResult){
		"valid":     func(*PackingResult) {},
		"operation": func(r *PackingResult) { r.OperationID = uuid.New() },
		"action":    func(r *PackingResult) { r.Action = BindPacking },
		"item":      func(r *PackingResult) { r.Packing.ID = uuid.New() },
		"parent":    func(r *PackingResult) { r.Packing.PacklistID = uuid.New() },
		"project": func(r *PackingResult) {
			r.Packing.ProjectID = uuid.New()
			r.Packing.Allocation.ProjectID = r.Packing.ProjectID
		},
		"allocation": func(r *PackingResult) {
			r.Packing.AllocationID = uuid.New()
			r.Packing.Allocation.ID = r.Packing.AllocationID
		},
		"allocation_equipment": func(r *PackingResult) { r.Packing.Allocation.EquipmentID = uuid.New() },
		"quantity":             func(r *PackingResult) { r.Packing.QuantityPacked++ },
		"revision":             func(r *PackingResult) { r.Packing.Revision-- },
		"status":               func(r *PackingResult) { r.Packing.Status = "loaded" },
		"accepted":             func(r *PackingResult) { r.AcceptedAt = time.Time{} },
		"over_prepared":        func(r *PackingResult) { r.Packing.QuantityPacked = 6 },
		"under_issued":         func(r *PackingResult) { r.Packing.QuantityPacked = 1 },
		"negative_return":      func(r *PackingResult) { r.Packing.Allocation.Returned = -1 },
		"over_return":          func(r *PackingResult) { r.Packing.Allocation.Returned = 3 },
		"over_damage":          func(r *PackingResult) { r.Packing.Allocation.ReturnedDamaged = 2 },
		"wrong_outstanding":    func(r *PackingResult) { r.Packing.Allocation.Outstanding = 0 },
		"counter_overflow": func(r *PackingResult) {
			r.Packing.Allocation.Returned = math.MaxInt
			r.Packing.Allocation.ReturnedDamaged = math.MaxInt
			r.Packing.Allocation.Outstanding = 4
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			command, result := packingFixture(SetPacked)
			change(&result)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var sent PackingCommand
				if req.Method != http.MethodPost || req.URL.Path != "/api/v1/rental/packing-commands" || req.Header.Get("Authorization") != "Bearer verified" {
					t.Error("transport lost authenticated command route")
				}
				if err := json.NewDecoder(req.Body).Decode(&sent); err != nil || sent != command {
					t.Error("immutable command changed")
				}
				response.Success(w, result)
			}))
			defer server.Close()
			_, err := NewClient(server.URL).ExecutePacking(context.Background(), "Bearer verified", command)
			if (err == nil) != (name == "valid") {
				t.Fatalf("ack validation: %v", err)
			}
		})
	}
}

func TestPackingClientValidatesBindingAndRemovalSemantics(t *testing.T) {
	for _, action := range []string{BindPacking, UnbindPacking} {
		for _, valid := range []bool{true, false} {
			command, result := packingFixture(action)
			if !valid {
				if action == BindPacking {
					result.Packing.QuantityPacked++
				} else {
					result.Packing.Status = "active"
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { response.Success(w, result) }))
			_, err := NewClient(server.URL).ExecutePacking(context.Background(), "Bearer verified", command)
			server.Close()
			if (err == nil) != valid {
				t.Fatalf("%s valid=%t: %v", action, valid, err)
			}
		}
	}
}

func TestPackingListValidatesParentCounterAndRemovalHistory(t *testing.T) {
	for _, change := range []string{"active", "removed", "parent", "project", "duplicate", "removed_issued", "wrong_counters"} {
		t.Run(change, func(t *testing.T) {
			command, result := packingFixture(UnbindPacking)
			p := result.Packing
			switch change {
			case "active":
				p.Status = "active"
			case "parent":
				p.PacklistID = uuid.New()
			case "project":
				p.ProjectID = uuid.New()
				p.Allocation.ProjectID = p.ProjectID
			case "removed_issued":
				p.QuantityPacked = 1
				p.Allocation.CheckedOut = 1
				p.Allocation.Outstanding = 1
			case "wrong_counters":
				p.Allocation.Returned = 1
			}
			lines := []PackingLine{p}
			if change == "duplicate" {
				lines = append(lines, p)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != http.MethodGet || req.URL.Path != "/api/v1/rental/packing" || req.Header.Get("Authorization") != "Bearer verified" || req.URL.Query().Get("project_id") != command.ProjectID.String() || req.URL.Query().Get("packlist_id") != command.PacklistID.String() {
					t.Error("read lost parent filters or authentication")
				}
				response.Success(w, lines)
			}))
			defer server.Close()
			_, err := NewClient(server.URL).ListPacking(context.Background(), "Bearer verified", command.ProjectID, command.PacklistID)
			if (err == nil) != (change == "active" || change == "removed") {
				t.Fatalf("read validation: %v", err)
			}
		})
	}
}
