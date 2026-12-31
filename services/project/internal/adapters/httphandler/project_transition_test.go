package httphandler_test

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"testing"
)

func TestProjectFormAndStatusShareTransitionPolicy(t *testing.T) {
	cases := []struct {
		from, to string
		allowed  bool
		gate     string
	}{
		{"inquiry", "completed", false, ""}, {"archived", "active", false, ""}, {"cancelled", "active", false, ""}, {"invoiced", "active", false, ""},
		{"inquiry", "offer_sent", true, ""}, {"active", "completed", true, rental.CloseProject}, {"completed", "active", true, rental.OpenProject},
		{"active", "active", true, ""}, {"inquiry", "inquiry", true, ""}, {"completed", "completed", true, rental.CloseProject}, {"archived", "archived", true, rental.CloseProject},
	}
	for _, tc := range cases {
		for _, method := range []string{"PUT", "PATCH"} {
			t.Run(method+"/"+tc.from+"/"+tc.to, func(t *testing.T) {
				h := newTestHarness()
				p := h.seedProject("Original", tc.from)
				path := "/api/v1/projects/" + p.ID.String()
				if method == "PATCH" {
					path += "/status"
				}
				op := uuid.New()
				body := map[string]any{"status": tc.to, "operation_id": op}
				if method == "PUT" {
					body["name"] = "Edited"
				}
				req := testutil.NewJSONRequest(method, path, body)
				req.Header.Set("Authorization", "Bearer "+h.adminToken())
				want := 409
				if tc.allowed {
					want = 200
					if method == "PATCH" {
						want = 204
					}
				}
				testutil.AssertStatus(t, h.do(req), want)
				current, err := h.projectRepo.GetByID(context.Background(), p.ID, h.tenantID)
				if err != nil {
					t.Fatal(err)
				}
				if !tc.allowed {
					if current.Status != tc.from || current.Name != "Original" || len(h.rentalCore.projectCommands) != 0 {
						t.Fatal("rejected transition changed project or invoked gate")
					}
					return
				}
				if current.Status != tc.to {
					t.Fatal("allowed status not saved")
				}
				if tc.gate == "" {
					if len(h.rentalCore.projectCommands) != 0 {
						t.Fatal("unexpected gate")
					}
				} else {
					if len(h.rentalCore.projectCommands) != 1 || h.rentalCore.projectCommands[0].Action != tc.gate {
						t.Fatal("wrong lifecycle gate")
					}
				}
				// Exact successful retry remains accepted, including terminal same-status.
				req = testutil.NewJSONRequest(method, path, body)
				req.Header.Set("Authorization", "Bearer "+h.adminToken())
				testutil.AssertStatus(t, h.do(req), want)
			})
		}
	}
}

func TestProjectStaleFormStatusCannotUndoConcurrentLifecycle(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Original", "inquiry")
	entered, release := make(chan struct{}), make(chan struct{})
	h.rentalCore.projectFn = func(_ context.Context, _ string, c rental.ProjectCommand) (*rental.ProjectResult, error) {
		close(entered)
		<-release
		return &rental.ProjectResult{OperationID: c.OperationID, ProjectID: c.ProjectID, Action: c.Action}, nil
	}
	done := make(chan int, 1)
	go func() {
		req := testutil.NewJSONRequest("PATCH", "/api/v1/projects/"+p.ID.String()+"/status", map[string]any{"status": "cancelled", "operation_id": uuid.New()})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		done <- h.do(req).Code
	}()
	<-entered
	stale := make(chan int, 1)
	go func() {
		req := testutil.NewJSONRequest("PUT", "/api/v1/projects/"+p.ID.String(), map[string]any{"status": "inquiry", "name": "Stale form"})
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		stale <- h.do(req).Code
	}()
	close(release)
	if <-done != 204 || <-stale != 409 {
		t.Fatal("stale form bypassed locked transition validation")
	}
	current, _ := h.projectRepo.GetByID(context.Background(), p.ID, h.tenantID)
	if current.Status != "cancelled" || current.Name != "Original" {
		t.Fatal("stale form changed project")
	}
}
