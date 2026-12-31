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

func TestPackingLifecycleAcknowledgementMustMatchExactTransition(t *testing.T) {
	for _, action := range []string{ClosePacking, OpenPacking} {
		for _, field := range []string{"valid", "operation", "action", "project", "packlist", "state", "version", "accepted"} {
			t.Run(action+"/"+field, func(t *testing.T) {
				c := PackingLifecycleCommand{OperationID: uuid.New(), Action: action, ProjectID: uuid.New(), PacklistID: uuid.New()}
				r := PackingLifecycleResult{OperationID: c.OperationID, Action: c.Action, ProjectID: c.ProjectID, PacklistID: c.PacklistID, State: "closed", Version: 2, AcceptedAt: time.Now()}
				if action == OpenPacking {
					r.State = "open"
				}
				switch field {
				case "operation":
					r.OperationID = uuid.New()
				case "action":
					r.Action = "other"
				case "project":
					r.ProjectID = uuid.New()
				case "packlist":
					r.PacklistID = uuid.New()
				case "state":
					if r.State == "open" {
						r.State = "closed"
					} else {
						r.State = "open"
					}
				case "version":
					r.Version = 0
				case "accepted":
					r.AcceptedAt = time.Time{}
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					var sent PackingLifecycleCommand
					if req.Method != http.MethodPost || req.URL.Path != "/api/v1/rental/packing-lifecycle-commands" || req.Header.Get("Authorization") != "Bearer verified" {
						t.Error("lifecycle transport changed")
					}
					if err := json.NewDecoder(req.Body).Decode(&sent); err != nil || sent != c {
						t.Error("lifecycle intent changed")
					}
					response.Success(w, r)
				}))
				defer server.Close()
				_, err := NewClient(server.URL).ExecutePackingLifecycle(context.Background(), "Bearer verified", c)
				if (err == nil) != (field == "valid") {
					t.Fatalf("ack validation: %v", err)
				}
			})
		}
	}
}
