package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func TestAIRequestsAreLimitedPerAccount(t *testing.T) {
	router := aiRouter("", "")
	tenant, busy := uuid.New(), uuid.New()
	send := func(user uuid.UUID) int {
		req := testutil.NewJSONRequest("POST", "/api/v1/ai/complete", map[string]any{"user_message": "Hallo"})
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(user, tenant, "person@example.invalid", "user"))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	for i := range 20 {
		if got := send(busy); got != http.StatusServiceUnavailable {
			t.Fatalf("Anfrage %d: Status %d", i+1, got)
		}
	}
	if got := send(busy); got != http.StatusTooManyRequests {
		t.Fatalf("21. Anfrage: Status %d", got)
	}
	if got := send(uuid.New()); got != http.StatusServiceUnavailable {
		t.Fatalf("anderes Konto wird mitgesperrt: Status %d", got)
	}
}
