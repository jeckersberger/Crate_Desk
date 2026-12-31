package httphandler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func TestConnectionPermissions(t *testing.T) {
	const base = "/api/v1/federation-connections"
	id := "/" + uuid.NewString()
	adminOnly := []string{
		"PUT " + base + "/profile", "POST " + base + "/profile/reset", "POST " + base + "/invitations",
		"POST " + base + "/invitations" + id + "/revoke", "POST " + base + "/preview", "POST " + base + "/connect",
		"POST " + base + id + "/disconnect",
	}
	shared := []string{"GET " + base, "GET " + base + "/profile", "GET " + base + "/invitations", "POST " + base + id + "/test"}
	h := newFedHarness()
	status := func(call, role string) int {
		method, path, _ := strings.Cut(call, " ")
		req := testutil.NewJSONRequest(method, path, map[string]any{"unexpected": true})
		if role != "" {
			req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", role)
		}
		return h.do(req).Code
	}
	for _, call := range adminOnly {
		if got := status(call, ""); got != http.StatusUnauthorized {
			t.Errorf("%s without sign-in: %d", call, got)
		}
		for _, role := range []string{"manager", "user", "viewer"} {
			if got := status(call, role); got != http.StatusForbidden {
				t.Errorf("%s as %s: %d", call, role, got)
			}
		}
	}
	for _, call := range shared {
		for _, role := range []string{"user", "viewer"} {
			if got := status(call, role); got != http.StatusForbidden {
				t.Errorf("%s as %s: %d", call, role, got)
			}
		}
	}
	// Misspelled fields are refused before anything happens.
	for _, call := range []string{"PUT " + base + "/profile", "POST " + base + "/invitations", "POST " + base + "/connect", "POST " + base + "/preview"} {
		if got := status(call, "admin"); got != http.StatusBadRequest {
			t.Errorf("%s with unknown field: %d", call, got)
		}
	}
}

func TestPartnerEndpointsExplainMissingSetup(t *testing.T) {
	h := newFedHarness() // without FEDERATION_ENCRYPTION_KEY
	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/federation-peer/call", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, http.StatusServiceUnavailable)
	testutil.AssertBodyContains(t, w, "PEER_UNAVAILABLE")
}
