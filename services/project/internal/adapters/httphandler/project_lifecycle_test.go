package httphandler_test

import (
	"context"
	stderrors "errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func TestLifecycleCloseAndReopenUseGateBeforeMasterWrite(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Lifecycle", domain.ProjectStatusActive)
	var states []string
	h.rentalCore.projectFn = func(ctx context.Context, auth string, cmd rental.ProjectCommand) (*rental.ProjectResult, error) {
		current, err := h.projectRepo.GetByID(ctx, p.ID, h.tenantID)
		if err != nil {
			t.Fatal(err)
		}
		states = append(states, current.Status)
		if auth == "" {
			t.Fatal("verified bearer missing")
		}
		return &rental.ProjectResult{OperationID: cmd.OperationID, ProjectID: cmd.ProjectID, Action: cmd.Action}, nil
	}
	for _, status := range []string{"completed", "active"} {
		req := testutil.NewJSONRequest("PUT", "/api/v1/projects/"+p.ID.String(), map[string]any{"status": status, "operation_id": uuid.New()})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), 200)
	}
	if len(states) != 2 || states[0] != "active" || states[1] != "completed" || h.rentalCore.projectCommands[0].Action != rental.CloseProject || h.rentalCore.projectCommands[1].Action != rental.OpenProject {
		t.Fatalf("incorrect lifecycle order: %v", states)
	}
}

func TestLifecycleRequiresKeyOnlyForGateMutations(t *testing.T) {
	for _, tc := range []struct {
		current, method, path, status string
		want                          int
	}{
		{"active", "PUT", "", "completed", 400}, {"completed", "PUT", "", "active", 400}, {"active", "DELETE", "", "", 400},
		{"active", "PATCH", "/status", "completed", 400}, {"inquiry", "PATCH", "/status", "offer_sent", 204}, {"active", "PUT", "", "", 200},
	} {
		h := newTestHarness()
		p := h.seedProject("Keys", tc.current)
		body := map[string]any{"name": "Edited"}
		if tc.status != "" {
			body["status"] = tc.status
		}
		req := testutil.NewJSONRequest(tc.method, "/api/v1/projects/"+p.ID.String()+tc.path, body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), tc.want)
		if len(h.rentalCore.projectCommands) != 0 {
			t.Fatal("missing key reached gate")
		}
	}
}

func TestLifecycleGateAcceptanceRecoversAfterMasterFailure(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Retry", domain.ProjectStatusActive)
	op := uuid.New()
	body := map[string]any{"status": "completed", "operation_id": op}
	h.projectRepo.updateErr = stderrors.New("local database failure")
	for i := 0; i < 2; i++ {
		req := testutil.NewJSONRequest("PUT", "/api/v1/projects/"+p.ID.String(), body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		want := 500
		if i == 1 {
			h.projectRepo.updateErr = nil
			want = 200
		}
		testutil.AssertStatus(t, h.do(req), want)
		if i == 0 {
			current, _ := h.projectRepo.GetByID(context.Background(), p.ID, h.tenantID)
			if current.Status != "active" {
				t.Fatal("failed local write changed master")
			}
		}
	}
	if len(h.rentalCore.projectCommands) != 2 || h.rentalCore.projectCommands[0] != h.rentalCore.projectCommands[1] || h.rentalCore.projectCommands[0].OperationID != op {
		t.Fatal("retry changed gate operation")
	}
	// Retry after a successful PATCH/PUT closure must also remain idempotent.
	req := testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", body)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(req), 204)
}

func TestLifecycleConcurrentMetadataCannotRevertClosure(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Before", domain.ProjectStatusActive)
	entered, release := make(chan struct{}), make(chan struct{})
	h.rentalCore.projectFn = func(_ context.Context, _ string, cmd rental.ProjectCommand) (*rental.ProjectResult, error) {
		close(entered)
		<-release
		return &rental.ProjectResult{OperationID: cmd.OperationID}, nil
	}
	closeDone := make(chan int, 1)
	editDone := make(chan int, 1)
	go func() {
		req := testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", map[string]any{"status": "completed", "operation_id": uuid.New()})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		closeDone <- h.do(req).Code
	}()
	<-entered
	go func() {
		req := testutil.NewJSONRequest("PUT", "/api/v1/projects/"+p.ID.String(), map[string]any{"name": "After"})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		editDone <- h.do(req).Code
	}()
	select {
	case <-editDone:
		t.Fatal("metadata mutation bypassed project lock")
	case <-time.After(30 * time.Millisecond):
	}
	// The inventory callback may read the project while its mutation lock is held.
	req := testutil.NewJSONRequest("GET", "/api/v1/projects/"+p.ID.String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(req), http.StatusOK)
	close(release)
	if <-closeDone != 204 || <-editDone != 200 {
		t.Fatal("concurrent mutations failed")
	}
	current, _ := h.projectRepo.GetByID(context.Background(), p.ID, h.tenantID)
	if current.Status != "completed" || current.Name != "After" {
		t.Fatalf("stale write reverted lifecycle: %+v", current)
	}
}

func TestLifecycleEmptyLegacyPacklistMetadataAllowsClose(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Authoritative closure", domain.ProjectStatusActive)
	h.packlistRepo.seedPacklist(&domain.Packlist{ID: uuid.New(), ProjectID: p.ID, TenantID: h.tenantID, Status: "packed"})
	req := testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", map[string]any{"status": "completed", "operation_id": uuid.New()})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	testutil.AssertStatus(t, h.do(req), 204)
	if len(h.rentalCore.projectCommands) != 1 {
		t.Fatal("closure did not require core evidence")
	}
}

func TestLifecycleLegacyMaterialRejectsCloseBeforeCore(t *testing.T) {
	for _, method := range []string{"PUT", "PATCH", "DELETE"} {
		h := newTestHarness()
		p := h.seedProject("Unreconciled", domain.ProjectStatusActive)
		h.projectRepo.legacyMaterial = true
		path := "/api/v1/projects/" + p.ID.String()
		if method == "PATCH" {
			path += "/status"
		}
		op := uuid.New()
		req := testutil.NewJSONRequest(method, path, map[string]any{"status": "completed", "operation_id": op})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		req.Header.Set("Idempotency-Key", op.String())
		testutil.AssertStatus(t, h.do(req), 409)
		if len(h.rentalCore.projectCommands) != 0 {
			t.Fatal("unreconciled legacy history reached core gate")
		}
		current, err := h.projectRepo.GetByID(context.Background(), p.ID, h.tenantID)
		if err != nil || current.Status != domain.ProjectStatusActive {
			t.Fatal("legacy project changed or deleted")
		}
	}
}

func TestLifecycleLegacyMaterialAllowsMetadataAndReopen(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Unreconciled", domain.ProjectStatusCompleted)
	h.projectRepo.legacyMaterial = true
	for _, body := range []map[string]any{{"name": "Edited metadata"}, {"status": "active", "operation_id": uuid.New()}} {
		req := testutil.NewJSONRequest("PUT", "/api/v1/projects/"+p.ID.String(), body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), 200)
	}
	if len(h.rentalCore.projectCommands) != 1 || h.rentalCore.projectCommands[0].Action != rental.OpenProject {
		t.Fatal("reopen blocked or metadata changed gate")
	}
}
