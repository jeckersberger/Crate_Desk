package httphandler_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func (h *testHarness) issueSetupToken(t *testing.T) string {
	t.Helper()
	token, err := h.setup.IssueToken(context.Background())
	if err != nil || token == "" {
		t.Fatalf("no setup token: %q %v", token, err)
	}
	return token
}

// Nobody may choose the token of a fresh installation from outside.
func TestSetupInit_CannotClaimFreshInstallation(t *testing.T) {
	h := newTestHarness()
	for _, path := range []string{"/api/v1/setup/init", "/api/v1/setup/complete"} {
		w := h.do(testutil.NewJSONRequest("POST", path, map[string]any{
			"token":   "chosen-by-a-stranger",
			"company": map[string]any{"name": "Fremd", "slug": "fremd"},
			"admin":   map[string]any{"email": "x@example.invalid", "password": "Fremdes-Passwort-1", "first_name": "X", "last_name": "Y"},
		}))
		testutil.AssertStatus(t, w, 403)
	}
	if h.setupRepo.state != nil {
		t.Fatal("a request must not open the setup")
	}
}

func TestSetupIssueToken_ClosedAfterSetup(t *testing.T) {
	h := newTestHarness()
	first, second := h.issueSetupToken(t), h.issueSetupToken(t)
	if first == second || len(second) != 32 {
		t.Fatalf("every start needs a new token: %q %q", first, second)
	}
	h.setupRepo.state.IsComplete = true
	if token, err := h.setup.IssueToken(context.Background()); err != nil || token != "" {
		t.Fatalf("no token after the setup: %q %v", token, err)
	}
}

// --- Setup Status ---

func TestSetupStatus_NoState(t *testing.T) {
	h := newTestHarness()

	// No setup state exists yet — should return a zero status.
	req := testutil.NewJSONRequest("GET", "/api/v1/setup/status", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	var body struct {
		Data struct {
			IsCompleted   bool `json:"is_completed"`
			HasSetupState bool `json:"has_setup_state"`
			HasSetupToken bool `json:"has_setup_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.IsCompleted || body.Data.HasSetupState || body.Data.HasSetupToken {
		t.Fatalf("unexpected setup status: %+v", body.Data)
	}
}

func TestSetupStatus_AfterInit(t *testing.T) {
	h := newTestHarness()

	h.issueSetupToken(t)

	// Now check status.
	req := testutil.NewJSONRequest("GET", "/api/v1/setup/status", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	var body struct {
		Data struct {
			IsCompleted   bool `json:"is_completed"`
			HasSetupState bool `json:"has_setup_state"`
			HasSetupToken bool `json:"has_setup_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.IsCompleted || !body.Data.HasSetupState || !body.Data.HasSetupToken {
		t.Fatalf("unexpected setup status: %+v", body.Data)
	}
}

// --- Setup Init ---

func TestSetupInit_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/setup/init", map[string]any{
		"token": h.issueSetupToken(t),
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "ready")
}

func TestSetupInit_EmptyToken(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/setup/init", map[string]any{
		"token": "",
	})
	w := h.do(req)

	// Empty token triggers domain.ErrInvalidSetupToken (403).
	testutil.AssertStatus(t, w, 403)
}

func TestSetupInit_EmptyBody(t *testing.T) {
	h := newTestHarness()

	// An empty body results in token="" after decode, which triggers ErrInvalidSetupToken.
	req := testutil.NewJSONRequest("POST", "/api/v1/setup/init", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 403)
}

func TestSetupInit_AlreadyCompleted(t *testing.T) {
	h := newTestHarness()

	token := h.issueSetupToken(t)

	completeReq := testutil.NewJSONRequest("POST", "/api/v1/setup/complete", map[string]any{
		"token": token,
		"company": map[string]any{
			"name": "TestCo",
			"slug": "testco",
		},
		"admin": map[string]any{
			"email":      "setup@test.de",
			"password":   "setuppass1",
			"first_name": "Setup",
			"last_name":  "Admin",
		},
	})
	h.do(completeReq)

	// Now try to init again — should get SETUP_COMPLETE (409).
	retryReq := testutil.NewJSONRequest("POST", "/api/v1/setup/init", map[string]any{
		"token": token,
	})
	w := h.do(retryReq)

	testutil.AssertStatus(t, w, 409)
	testutil.AssertBodyContains(t, w, "SETUP_COMPLETE")
}

func TestSetupInit_WrongToken(t *testing.T) {
	h := newTestHarness()

	h.issueSetupToken(t)

	// Now try to init with a wrong token.
	retryReq := testutil.NewJSONRequest("POST", "/api/v1/setup/init", map[string]any{
		"token": "wrong-token",
	})
	w := h.do(retryReq)

	testutil.AssertStatus(t, w, 403)
	testutil.AssertBodyContains(t, w, "INVALID_SETUP_TOKEN")
}

// --- Setup Complete ---

func TestSetupComplete_Success(t *testing.T) {
	h := newTestHarness()

	token := h.issueSetupToken(t)

	// Now complete the setup.
	completeReq := testutil.NewJSONRequest("POST", "/api/v1/setup/complete", map[string]any{
		"token": token,
		"company": map[string]any{
			"name": "TestCo",
			"slug": "testco",
		},
		"admin": map[string]any{
			"email":      "admin@testco.de",
			"password":   "securepass1",
			"first_name": "Test",
			"last_name":  "Admin",
		},
	})
	w := h.do(completeReq)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "testco")
	testutil.AssertBodyContains(t, w, "admin@testco.de")
	testutil.AssertBodyContains(t, w, "tokens")

	status := h.do(testutil.NewJSONRequest("GET", "/api/v1/setup/status", nil))
	testutil.AssertStatus(t, status, 200)
	var body struct {
		Data struct {
			IsCompleted bool `json:"is_completed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(status.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Data.IsCompleted {
		t.Fatalf("setup must be complete after successful setup: %s", status.Body.String())
	}
}

func TestSetupComplete_MissingCompany(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/setup/complete", map[string]any{
		"token": "my-token",
		"company": map[string]any{
			"name": "",
			"slug": "",
		},
		"admin": map[string]any{
			"email":    "admin@testco.de",
			"password": "securepass1",
		},
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestSetupComplete_MissingAdminCredentials(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/setup/complete", map[string]any{
		"token": "my-token",
		"company": map[string]any{
			"name": "TestCo",
			"slug": "testco",
		},
		"admin": map[string]any{
			"email":    "",
			"password": "",
		},
	})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestSetupComplete_EmptyBody(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/setup/complete", map[string]any{})
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestSetupComplete_AlreadyCompleted(t *testing.T) {
	h := newTestHarness()

	token := h.issueSetupToken(t)

	// First complete.
	completeReq := testutil.NewJSONRequest("POST", "/api/v1/setup/complete", map[string]any{
		"token": token,
		"company": map[string]any{
			"name": "C1",
			"slug": "c1",
		},
		"admin": map[string]any{
			"email":      "a@c1.de",
			"password":   "securepass1",
			"first_name": "A",
			"last_name":  "B",
		},
	})
	w1 := h.do(completeReq)
	testutil.AssertStatus(t, w1, 201)

	// Second complete should fail.
	retryReq := testutil.NewJSONRequest("POST", "/api/v1/setup/complete", map[string]any{
		"token": token,
		"company": map[string]any{
			"name": "C2",
			"slug": "c2",
		},
		"admin": map[string]any{
			"email":      "b@c2.de",
			"password":   "securepass1",
			"first_name": "C",
			"last_name":  "D",
		},
	})
	w := h.do(retryReq)

	testutil.AssertStatus(t, w, 409)
	testutil.AssertBodyContains(t, w, "SETUP_COMPLETE")
}
