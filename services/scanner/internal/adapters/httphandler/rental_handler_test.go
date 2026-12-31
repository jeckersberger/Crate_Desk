package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

type handlerRental struct {
	commands []rental.Command
	auth     string
	err      error
}

func (g *handlerRental) Execute(_ context.Context, auth string, cmd rental.Command) (*rental.Result, error) {
	g.auth = auth
	g.commands = append(g.commands, cmd)
	if g.err != nil {
		return nil, g.err
	}
	project := uuid.New()
	if cmd.ProjectID != nil {
		project = *cmd.ProjectID
	}
	return &rental.Result{OperationID: cmd.OperationID, Action: cmd.Action, Allocation: rental.Allocation{ProjectID: project, EquipmentID: cmd.EquipmentID}}, nil
}
func (g *handlerRental) ListEquipment(context.Context, string, uuid.UUID) ([]rental.Allocation, error) {
	return nil, g.err
}

func TestPhysicalHandlerForwardsBearerThroughRealRentalClient(t *testing.T) {
	var command rental.Command
	var auth, tenantHeader, internalHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/rental/commands" {
			t.Errorf("unexpectedpath:%s", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		tenantHeader = r.Header.Get("X-Tenant-ID")
		internalHeader = r.Header.Get("X-Internal-Service")
		if err := json.NewDecoder(r.Body).Decode(&command); err != nil {
			t.Error(err)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": rental.Result{OperationID: command.OperationID, Action: command.Action,
			AcceptedAt: time.Now(), Allocation: rental.Allocation{ID: uuid.New(), ProjectID: *command.ProjectID, EquipmentID: command.EquipmentID}}})
	}))
	defer server.Close()
	h := newTestHarness(rental.NewClient(server.URL))
	clientEvent, project, equipment := uuid.New(), uuid.New(), uuid.New()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkout", map[string]any{
		"project_id": project, "items": []map[string]any{{"event_id": clientEvent, "equipment_id": equipment, "quantity": 3}},
	})
	verified := "Bearer " + h.token("user")
	req.Header.Set("Authorization", verified)
	req.Header.Set("X-Tenant-ID", uuid.NewString())
	testutil.AssertStatus(t, h.do(req), 201)
	want := uuid.NewSHA1(uuid.NameSpaceOID, []byte(h.tenantID.String()+":"+clientEvent.String()))
	if auth != verified || tenantHeader != "" || internalHeader != "" || command.OperationID != want || command.Quantity != 3 || command.EquipmentID != equipment || *command.ProjectID != project {
		t.Fatal("forwarded command identity/auth differs")
	}
	if len(h.eventRepo.events) != 1 {
		t.Fatal("accepted movement missing scanner history")
	}
}

func TestPhysicalHandlerIdempotencyHeaderDerivesStableDistinctItems(t *testing.T) {
	core := &handlerRental{}
	h := newTestHarness(core)
	operation := uuid.NewString()
	body := map[string]any{"project_id": uuid.NewString(), "items": []map[string]any{
		{"equipment_id": uuid.NewString()}, {"equipment_id": uuid.NewString()},
	}}
	for i := 0; i < 2; i++ {
		req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkout", body)
		req.Header.Set("Authorization", "Bearer "+h.token("user"))
		req.Header.Set("Idempotency-Key", operation)
		testutil.AssertStatus(t, h.do(req), 201)
	}
	if len(core.commands) != 4 || core.commands[0].OperationID == core.commands[1].OperationID || core.commands[0].OperationID != core.commands[2].OperationID || core.commands[1].OperationID != core.commands[3].OperationID || len(h.eventRepo.events) != 2 {
		t.Fatal("unstable batch operation IDs")
	}
}

func TestPhysicalHandlerMissingAndMismatchedKeysRejectBeforeCore(t *testing.T) {
	for _, tc := range []struct{ header, body string }{{"", ""}, {"bad", ""}, {uuid.NewString(), uuid.NewString()}} {
		core := &handlerRental{}
		h := newTestHarness(core)
		req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkout", map[string]any{
			"operation_id": tc.body, "project_id": uuid.NewString(), "items": []map[string]any{{"equipment_id": uuid.NewString()}},
		})
		req.Header.Set("Authorization", "Bearer "+h.token("user"))
		req.Header.Set("Idempotency-Key", tc.header)
		testutil.AssertStatus(t, h.do(req), 400)
		if len(core.commands) != 0 || len(h.eventRepo.events) != 0 {
			t.Fatal("invalid request reached core")
		}
	}
}

func TestPhysicalHandlerTypedFailureDoesNotAcknowledge(t *testing.T) {
	for _, status := range []int{403, 409, 503} {
		core := &handlerRental{err: apperrors.New("CORE_REJECTED", "core rejected", status)}
		h := newTestHarness(core)
		req := testutil.NewJSONRequest("POST", "/api/v1/scanner/bulk", map[string]any{"events": []map[string]any{{
			"event_id": uuid.NewString(), "action": "checkin", "equipment_id": uuid.NewString(), "quantity": 1,
		}}})
		req.Header.Set("Authorization", "Bearer "+h.token("user"))
		testutil.AssertStatus(t, h.do(req), status)
		if len(h.eventRepo.events) != 0 || len(h.eventRepo.processedEvents) != 0 {
			t.Fatal("rejected movement acknowledged")
		}
	}
}

func TestPhysicalHandlerMissingCoreFailsClosed(t *testing.T) {
	h := newTestHarness(nil)
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkin", map[string]any{
		"items": []map[string]any{{"event_id": uuid.NewString(), "equipment_id": uuid.NewString()}},
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	testutil.AssertStatus(t, h.do(req), 503)
	if len(h.eventRepo.events) != 0 {
		t.Fatal("unavailable core logged success")
	}
}

func TestPhysicalHandlerNoBearerDoesNotReachCore(t *testing.T) {
	core := &handlerRental{}
	h := newTestHarness(core)
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkout", map[string]any{
		"operation_id": uuid.NewString(), "project_id": uuid.NewString(), "items": []map[string]any{{"equipment_id": uuid.NewString()}},
	})
	req.Header.Set("X-Tenant-ID", h.tenantID.String())
	req.Header.Set("X-Internal-Service", "scanner")
	testutil.AssertStatus(t, h.do(req), 401)
	if len(core.commands) != 0 {
		t.Fatal("unverified identity reached core")
	}
}
