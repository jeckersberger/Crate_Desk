package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type mockRentalCore struct {
	periodCommands           []rental.PeriodCommand
	period                   *rental.PeriodResult
	requireMovementSource    bool
	packingLifecycle         map[uuid.UUID]*rental.PackingLifecycleResult
	packingVersions          map[uuid.UUID]int64
	packingLifecycleCommands []rental.PackingLifecycleCommand
	packingLines             map[uuid.UUID]rental.PackingLine
	packingResults           map[uuid.UUID]*rental.PackingResult
	packingCommands          []rental.PackingCommand
	packingMovements         map[uuid.UUID]*rental.Result
	requirements             map[uuid.UUID]rental.Requirement
	requirementResults       map[uuid.UUID]*rental.RequirementResult
	requirementCommands      []rental.RequirementCommand
	projectCommands          []rental.ProjectCommand
	projectFn                func(context.Context, string, rental.ProjectCommand) (*rental.ProjectResult, error)
	allocations              []rental.Allocation
	commands                 []rental.Command
	auth                     string
	err                      error
	reads                    int
}

func (m *mockRentalCore) ExecuteProject(ctx context.Context, auth string, cmd rental.ProjectCommand) (*rental.ProjectResult, error) {
	m.projectCommands = append(m.projectCommands, cmd)
	m.auth = auth
	if m.projectFn != nil {
		return m.projectFn(ctx, auth, cmd)
	}
	if m.err != nil {
		return nil, m.err
	}
	if cmd.Action == rental.CloseProject {
		for _, allocation := range m.allocations {
			if allocation.Outstanding > 0 || (allocation.Status != "released" && allocation.Quantity > allocation.Returned+allocation.ReturnedDamaged) {
				return nil, errors.ErrConflict
			}
		}
	}
	state := "closed"
	if cmd.Action == rental.OpenProject {
		state = "open"
	}
	return &rental.ProjectResult{OperationID: cmd.OperationID, ProjectID: cmd.ProjectID, Action: cmd.Action, State: state, AcceptedAt: time.Now()}, nil
}

func (m *mockRentalCore) Execute(_ context.Context, auth string, command rental.Command) (*rental.Result, error) {
	m.auth = auth
	m.commands = append(m.commands, command)
	if m.err != nil {
		return nil, m.err
	}
	if m.packingLines != nil && (command.Action == rental.Checkout || command.Action == rental.Checkin) {
		return m.packingMovement(command)
	}
	return &rental.Result{OperationID: command.OperationID, Allocation: rental.Allocation{
		ID: uuid.New(), ProjectID: *command.ProjectID, EquipmentID: command.EquipmentID,
		Quantity: command.Quantity, StartsAt: command.StartsAt, EndsAt: command.EndsAt, Status: "allocated",
	}}, nil
}

func (m *mockRentalCore) ListProject(_ context.Context, auth string, _ uuid.UUID) ([]rental.Allocation, error) {
	m.auth = auth
	m.reads++
	return m.allocations, m.err
}

func TestRentalAddForwardsVerifiedBearerAndAbsoluteQuantity(t *testing.T) {
	var got rental.Command
	var gotAuth, gotTenant string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/rental/commands" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotAuth, gotTenant = r.Header.Get("Authorization"), r.Header.Get("X-Tenant-ID")
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": rental.Result{OperationID: got.OperationID,
			Action: got.Action, AcceptedAt: time.Now(), Allocation: rental.Allocation{
				ID: uuid.New(), ProjectID: *got.ProjectID, EquipmentID: got.EquipmentID, Quantity: got.Quantity,
				Status: "allocated", StartsAt: got.StartsAt, EndsAt: got.EndsAt,
			}}})
	}))
	defer server.Close()
	h := newTestHarness(rental.NewClient(server.URL))
	p := h.seedProject("Allocation", domain.ProjectStatusConfirmed)
	setup, teardown := p.StartDate.Add(-24*time.Hour), p.EndDate.Add(24*time.Hour)
	p.SetupDate, p.TeardownDate = &setup, &teardown
	op, equipment := uuid.New(), uuid.New()
	req := testutil.NewJSONRequest("POST", "/api/v1/projects/"+p.ID.String()+"/equipment", map[string]any{
		"equipment_id": equipment, "quantity": 3, "operation_id": op,
	})
	bareToken := "Bearer " + h.adminToken()
	req.Header.Set("Authorization", bareToken)
	req.Header.Set("X-Tenant-ID", uuid.NewString())
	w := h.do(req)
	testutil.AssertStatus(t, w, 201)
	if gotAuth != bareToken || gotTenant != "" {
		t.Fatalf("authentication forwarding mismatch")
	}
	if got.OperationID != op || got.EquipmentID != equipment || got.ProjectID == nil || *got.ProjectID != p.ID || got.Quantity != 3 || got.Action != rental.Allocate {
		t.Fatalf("wrong command: %+v", got)
	}
	if got.StartsAt == nil || !got.StartsAt.Equal(rental.DayStart(setup)) || got.EndsAt == nil || !got.EndsAt.Equal(rental.DayEnd(teardown)) {
		t.Fatal("operational buffers omitted")
	}
	if len(h.equipmentRepo.items) != 0 {
		t.Fatal("legacy writer used")
	}
}

func TestRentalOperationKeyValidation(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		body         uuid.UUID
		status       int
	}{
		{"missing", "", uuid.Nil, 400}, {"invalid", "not-a-uuid", uuid.Nil, 400},
		{"nil", uuid.Nil.String(), uuid.Nil, 400}, {"mismatch", uuid.NewString(), uuid.New(), 400},
		{"header", uuid.NewString(), uuid.Nil, 201}, {"body", "", uuid.New(), 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness()
			p := h.seedProject("Allocation", domain.ProjectStatusConfirmed)
			req := testutil.NewJSONRequest("POST", "/api/v1/projects/"+p.ID.String()+"/equipment", map[string]any{
				"equipment_id": uuid.New(), "quantity": 2, "operation_id": tc.body,
			})
			req.Header.Set("Authorization", "Bearer "+h.adminToken())
			req.Header.Set("Idempotency-Key", tc.header)
			testutil.AssertStatus(t, h.do(req), tc.status)
			if tc.status == 400 && len(h.rentalCore.commands) != 0 {
				t.Fatal("invalid key reached core")
			}
		})
	}
}

func TestRentalRejectsCrossTenantBeforeCore(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Other tenant", domain.ProjectStatusConfirmed)
	p.TenantID = uuid.New()
	for _, method := range []string{"GET", "POST", "DELETE"} {
		path := "/api/v1/projects/" + p.ID.String() + "/equipment"
		if method == "DELETE" {
			path += "/" + uuid.NewString()
		}
		req := testutil.NewJSONRequest(method, path, map[string]any{"equipment_id": uuid.New(), "quantity": 1, "operation_id": uuid.New()})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		req.Header.Set("X-Tenant-ID", p.TenantID.String())
		testutil.AssertStatus(t, h.do(req), 404)
	}
	if h.rentalCore.reads != 0 || len(h.rentalCore.commands) != 0 {
		t.Fatal("cross-tenant request reached core")
	}
}

func TestRentalMissingCoreFailsClosed(t *testing.T) {
	h := newTestHarness(nil)
	p := h.seedProject("Core unavailable", domain.ProjectStatusActive)
	for _, tc := range []struct {
		method, suffix string
		body           any
	}{
		{"GET", "/equipment", nil}, {"POST", "/equipment", map[string]any{"equipment_id": uuid.New(), "quantity": 1, "operation_id": uuid.New()}},
		{"DELETE", "/equipment/" + uuid.NewString(), nil}, {"DELETE", "", nil},
		{"PATCH", "/status", map[string]any{"status": "completed"}}, {"PUT", "", map[string]any{"status": "cancelled"}},
	} {
		req := testutil.NewJSONRequest(tc.method, "/api/v1/projects/"+p.ID.String()+tc.suffix, tc.body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), 503)
	}
	if p.Status != domain.ProjectStatusActive || len(h.equipmentRepo.items) != 0 {
		t.Fatal("failed closed operation mutated project")
	}
}

func TestRentalListMapsCountersAndFiltersReleased(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Partial return", domain.ProjectStatusActive)
	a := rental.Allocation{ID: uuid.New(), ProjectID: p.ID, EquipmentID: uuid.New(), Quantity: 12,
		CheckedOut: 12, Returned: 10, ReturnedDamaged: 1, Outstanding: 1, Status: "checked_out", StartsAt: p.StartDate, EndsAt: p.EndDate}
	h.rentalCore.allocations = []rental.Allocation{a, {ID: uuid.New(), ProjectID: p.ID, Status: "released"}}
	req := testutil.NewJSONRequest("GET", "/api/v1/projects/"+p.ID.String()+"/equipment", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
	var body struct {
		Data []domain.ProjectEquipment `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 {
		t.Fatalf("items = %d", len(body.Data))
	}
	got := body.Data[0]
	if got.ID != a.ID || got.EquipmentID != a.EquipmentID || got.Quantity != 12 || got.CheckedOut != 12 || got.Returned != 10 || got.ReturnedDamaged != 1 || got.Outstanding != 1 || got.Status != "checked_out" {
		t.Fatalf("incorrect projection: %+v", got)
	}
}

func TestRentalShowsConsumedMaterialAndLetsTheProjectClose(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Verbrauch", domain.ProjectStatusActive)
	h.rentalCore.allocations = []rental.Allocation{{ID: uuid.New(), ProjectID: p.ID, EquipmentID: uuid.New(), Quantity: 10,
		CheckedOut: 10, Returned: 10, Consumed: 7, Status: "returned", StartsAt: p.StartDate, EndsAt: p.EndDate}}
	req := testutil.NewJSONRequest("GET", "/api/v1/projects/"+p.ID.String()+"/equipment", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, `"consumed":7`)
	req = testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", map[string]any{"status": "completed"})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	req.Header.Set("Idempotency-Key", uuid.NewString())
	testutil.AssertStatus(t, h.do(req), 204)
}

func TestRentalOutstandingPreventsClosure(t *testing.T) {
	for _, tc := range []struct{ method, suffix, status string }{
		{"DELETE", "", ""}, {"PATCH", "/status", "completed"}, {"PATCH", "/status", "cancelled"}, {"PUT", "", "archived"},
	} {
		h := newTestHarness()
		p := h.seedProject("Outstanding", domain.ProjectStatusActive)
		h.rentalCore.allocations = []rental.Allocation{{ProjectID: p.ID, Outstanding: 1}}
		req := testutil.NewJSONRequest(tc.method, "/api/v1/projects/"+p.ID.String()+tc.suffix, map[string]any{"status": tc.status})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		req.Header.Set("Idempotency-Key", uuid.NewString())
		testutil.AssertStatus(t, h.do(req), 409)
		if p.Status != domain.ProjectStatusActive {
			t.Fatal("project closed with outstanding material")
		}
	}
}

func TestRentalUnavailableReadPreventsClosure(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Unavailable", domain.ProjectStatusActive)
	h.rentalCore.err = errors.New("RENTAL_UNAVAILABLE", "unavailable", 503)
	req := testutil.NewJSONRequest("DELETE", "/api/v1/projects/"+p.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	req.Header.Set("Idempotency-Key", uuid.NewString())
	testutil.AssertStatus(t, h.do(req), 503)
}

func TestRentalUnissuedCommitmentsPreventOrphanedCapacity(t *testing.T) {
	for _, method := range []string{"DELETE", "PUT"} {
		h := newTestHarness()
		p := h.seedProject("Unused commitments", domain.ProjectStatusActive)
		h.rentalCore.allocations = []rental.Allocation{{ProjectID: p.ID, Quantity: 3, Status: "planned"}}
		req := testutil.NewJSONRequest(method, "/api/v1/projects/"+p.ID.String(), map[string]any{"status": "cancelled"})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		req.Header.Set("Idempotency-Key", uuid.NewString())
		testutil.AssertStatus(t, h.do(req), 409)
		if p.Status != domain.ProjectStatusActive {
			t.Fatal("project closed while unissued capacity remained committed")
		}
	}
}

func TestRentalRemoveResolvesAssignmentAndReplaysStableCommand(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Release", domain.ProjectStatusConfirmed)
	a := rental.Allocation{ID: uuid.New(), ProjectID: p.ID, EquipmentID: uuid.New(), Quantity: 2, Status: "allocated"}
	h.rentalCore.allocations = []rental.Allocation{a}
	op := uuid.NewString()
	for i := 0; i < 2; i++ {
		req := testutil.NewJSONRequest("DELETE", "/api/v1/projects/"+p.ID.String()+"/equipment/"+a.ID.String(), nil)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		req.Header.Set("Idempotency-Key", op)
		testutil.AssertStatus(t, h.do(req), 204)
		h.rentalCore.allocations[0].Status = "released"
	}
	if len(h.rentalCore.commands) != 2 {
		t.Fatalf("commands = %d", len(h.rentalCore.commands))
	}
	for _, cmd := range h.rentalCore.commands {
		if cmd.OperationID.String() != op || cmd.EquipmentID != a.EquipmentID || cmd.ProjectID == nil || *cmd.ProjectID != p.ID || cmd.Action != rental.Release {
			t.Fatalf("wrong release: %+v", cmd)
		}
	}
}

func TestRentalRemoveRejectsMissingOperationAndForeignAssignment(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Release", domain.ProjectStatusConfirmed)
	a := rental.Allocation{ID: uuid.New(), ProjectID: uuid.New(), EquipmentID: uuid.New()}
	h.rentalCore.allocations = []rental.Allocation{a}
	for _, keyed := range []bool{false, true} {
		req := testutil.NewJSONRequest("DELETE", "/api/v1/projects/"+p.ID.String()+"/equipment/"+a.ID.String(), nil)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		want := 400
		if keyed {
			req.Header.Set("Idempotency-Key", uuid.NewString())
			want = 404
		}
		testutil.AssertStatus(t, h.do(req), want)
	}
	if len(h.rentalCore.commands) != 0 {
		t.Fatal("invalid release reached core")
	}
}

func TestRentalAllocationExplicitIntervalAndInvalidQuantity(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Dates", domain.ProjectStatusConfirmed)
	for _, tc := range []struct {
		quantity    int
		from, until string
		want        int
	}{
		{2, "2026-10-01", "2026-10-03", 201},
		{2, "2026-10-01", "2026-10-01", 201},
		{0, "2026-10-01", "2026-10-03", 400},
		{-1, "2026-10-01", "2026-10-03", 400},
		{2, "bad", "2026-10-03", 400},
		{2, "2026-10-03", "2026-10-01", 400},
	} {
		req := testutil.NewJSONRequest("POST", "/api/v1/projects/"+p.ID.String()+"/equipment", map[string]any{
			"equipment_id": uuid.New(), "operation_id": uuid.New(), "quantity": tc.quantity,
			"allocated_from": tc.from, "allocated_until": tc.until,
		})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), tc.want)
	}
	if len(h.rentalCore.commands) != 2 {
		t.Fatalf("commands = %d", len(h.rentalCore.commands))
	}
	cmd := h.rentalCore.commands[0]
	if cmd.StartsAt.Format("2006-01-02") != "2026-10-01" || cmd.EndsAt.Format("2006-01-02") != "2026-10-04" {
		t.Fatal("explicit allocation dates ignored")
	}
	oneDay := h.rentalCore.commands[1]
	if oneDay.EndsAt.Sub(*oneDay.StartsAt) != 24*time.Hour {
		t.Fatal("single-day project must reserve the full day")
	}
}

func TestWarehouseStaffMayTakeAnUnplannedDeviceAlong(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Extra", domain.ProjectStatusActive)
	viewer := testutil.MakeTestToken(h.userID, h.tenantID, "viewer@test.de", "viewer")
	for token, status := range map[string]int{h.userToken(): 201, viewer: 403} {
		req := testutil.NewJSONRequest("POST", "/api/v1/projects/"+p.ID.String()+"/equipment", map[string]any{"equipment_id": uuid.New(), "operation_id": uuid.New(), "quantity": 1})
		req.Header.Set("Authorization", "Bearer "+token)
		testutil.AssertStatus(t, h.do(req), status)
	}
	if len(h.rentalCore.commands) != 1 {
		t.Fatalf("commands = %d", len(h.rentalCore.commands))
	}
}
