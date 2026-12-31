package rental

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCaseClientSupportsLargeFrozenGroupAndPreservesAuthorization(t *testing.T) {
	id := uuid.New()
	op := uuid.New()
	large := strings.Repeat("x", (1<<20)+512)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/flightcase-dispatches/"+id.String()+"/commands" || r.Header.Get("Authorization") != "Bearer scoped" {
			t.Error("group route or authorization changed")
		}
		var command CaseDispatchCommand
		if json.NewDecoder(r.Body).Decode(&command) != nil || command.OperationID != op {
			t.Error("operation changed")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": CaseDispatchReceipt{OperationID: op, ManifestJSON: large}})
	}))
	defer server.Close()
	result, err := NewClient(server.URL).ExecuteCaseDispatch(context.Background(), "Bearer scoped", id, CaseDispatchCommand{OperationID: op, Action: "checkout", ExpectedRevision: 3})
	if err != nil || result.OperationID != op || result.ManifestJSON != large {
		t.Fatal("large inventory group truncated", err)
	}
}
