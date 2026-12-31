package rental

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

func requirementFixture() (RequirementCommand, RequirementResult) {
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	allocation := uuid.New()
	c := RequirementCommand{OperationID: uuid.New(), RequirementID: uuid.New(), ProjectID: uuid.New(), EquipmentID: uuid.New(), Kind: RequirementReservation,
		Quantity: 3, StartsAt: now, EndsAt: now.Add(48 * time.Hour), Status: RequirementConfirmed, ExpectedRevision: 1}
	r := RequirementResult{OperationID: c.OperationID, AcceptedAt: now, Requirement: Requirement{ID: c.RequirementID, ProjectID: c.ProjectID, EquipmentID: c.EquipmentID,
		Kind: c.Kind, Quantity: c.Quantity, StartsAt: c.StartsAt, EndsAt: c.EndsAt, Status: c.Status, Revision: 2, AllocationID: &allocation}}
	return c, r
}

func TestRequirementClientRejectsUnrelatedAcknowledgement(t *testing.T) {
	mutations := map[string]func(*RequirementResult){
		"valid":       func(*RequirementResult) {},
		"operation":   func(r *RequirementResult) { r.OperationID = uuid.New() },
		"requirement": func(r *RequirementResult) { r.Requirement.ID = uuid.New() },
		"project":     func(r *RequirementResult) { r.Requirement.ProjectID = uuid.New() },
		"equipment":   func(r *RequirementResult) { r.Requirement.EquipmentID = uuid.New() },
		"quantity":    func(r *RequirementResult) { r.Requirement.Quantity++ },
		"dates":       func(r *RequirementResult) { r.Requirement.EndsAt = r.Requirement.EndsAt.Add(time.Hour) },
		"kind":        func(r *RequirementResult) { r.Requirement.Kind = RequirementPacklist },
		"state":       func(r *RequirementResult) { r.Requirement.Status = RequirementPending },
		"revision":    func(r *RequirementResult) { r.Requirement.Revision++ },
		"allocation":  func(r *RequirementResult) { r.Requirement.AllocationID = nil },
		"accepted":    func(r *RequirementResult) { r.AcceptedAt = time.Time{} },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			command, result := requirementFixture()
			mutate(&result)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var sent RequirementCommand
				if r.Method != "POST" || r.URL.Path != "/api/v1/rental/requirement-commands" || r.Header.Get("Authorization") != "Bearer verified" {
					t.Error("incorrect transport")
				}
				if err := json.NewDecoder(r.Body).Decode(&sent); err != nil || sent != command {
					t.Error("command changed")
				}
				response.Success(w, result)
			}))
			defer server.Close()
			_, err := NewClient(server.URL).ExecuteRequirement(context.Background(), "Bearer verified", command)
			if (err == nil) != (name == "valid") {
				t.Fatalf("ack validation: %v", err)
			}
		})
	}
}

func TestRequirementListValidatesFilteringAndStates(t *testing.T) {
	for _, change := range []string{"valid", "project", "equipment", "kind", "status", "dates", "allocation", "revision"} {
		t.Run(change, func(t *testing.T) {
			command, result := requirementFixture()
			r := result.Requirement
			switch change {
			case "project":
				r.ProjectID = uuid.New()
			case "equipment":
				r.EquipmentID = uuid.New()
			case "kind":
				r.Kind = "unknown"
			case "status":
				r.Status = "packed"
			case "dates":
				r.EndsAt = r.StartsAt
			case "allocation":
				r.AllocationID = nil
			case "revision":
				r.Revision = 0
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/api/v1/rental/requirements" || req.URL.Query().Get("project_id") != command.ProjectID.String() || req.URL.Query().Get("equipment_id") != command.EquipmentID.String() {
					t.Error("filters lost")
				}
				response.Success(w, []Requirement{r})
			}))
			defer server.Close()
			_, err := NewClient(server.URL).ListRequirements(context.Background(), "Bearer verified", &command.ProjectID, &command.EquipmentID)
			if (err == nil) != (change == "valid") {
				t.Fatalf("list validation: %v", err)
			}
		})
	}
}

func TestClientRejectsAcknowledgementForDifferentAllocation(t *testing.T) {
	project, allocation := uuid.New(), uuid.New()
	command := Command{OperationID: uuid.New(), Action: Checkout, ProjectID: &project, EquipmentID: uuid.New(), AllocationID: &allocation, Quantity: 1}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Success(w, Result{OperationID: command.OperationID, Action: command.Action, AcceptedAt: time.Now(), Allocation: Allocation{ID: uuid.New(), ProjectID: project, EquipmentID: command.EquipmentID}})
	}))
	defer server.Close()
	if _, err := NewClient(server.URL).Execute(context.Background(), "Bearer verified", command); err == nil {
		t.Fatal("wrong allocation acknowledgement accepted")
	}
}
