package httphandler_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func TestProjectCreationRoutesRequireRoleAndService(t *testing.T) {
	h := newTestHarness()
	source := h.seedProject("Vorlage", "confirmed")
	for _, path := range []string{"/api/v1/projects/" + source.ID.String() + "/copy", "/api/v1/projects/from-quote"} {
		for token, status := range map[string]int{"": 401, h.userToken(): 403, h.managerToken(): 503} {
			req := testutil.NewJSONRequest("POST", path, map[string]any{"operation_id": uuid.New(), "quote_id": uuid.New()})
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			testutil.AssertStatus(t, h.do(req), status)
		}
	}
}

func TestProjectInputErrorsAreClientErrors(t *testing.T) {
	h := newTestHarness()
	for _, body := range []map[string]any{
		{"name": strings.Repeat("x", 2000)},
		{"name": "A", "budget": 99999999999999},
		{"name": "A", "budget": -50000},
	} {
		req := testutil.NewJSONRequest("POST", "/api/v1/projects", body)
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		testutil.AssertStatus(t, h.do(req), 400)
	}
	req := testutil.NewJSONRequest("POST", "/api/v1/projects", map[string]any{"name": "A", "start_date": "10.04.2026"})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)
	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "2026-04-10")
}
