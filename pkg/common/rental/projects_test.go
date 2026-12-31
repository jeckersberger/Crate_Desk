package rental

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

func TestProjectClientRequiresExactLifecycleAcknowledgement(t *testing.T) {
	for _, action := range []string{CloseProject, OpenProject} {
		for _, field := range []string{"valid", "operation", "project", "action", "state", "time"} {
			t.Run(action+"/"+field, func(t *testing.T) {
				command := ProjectCommand{OperationID: uuid.New(), ProjectID: uuid.New(), Action: action}
				state := "closed"
				if action == OpenProject {
					state = "open"
				}
				result := ProjectResult{OperationID: command.OperationID, ProjectID: command.ProjectID, Action: action, State: state, AcceptedAt: time.Now().UTC()}
				switch field {
				case "operation":
					result.OperationID = uuid.New()
				case "project":
					result.ProjectID = uuid.New()
				case "action":
					result.Action = "checkout"
				case "state":
					result.State = "unknown"
				case "time":
					result.AcceptedAt = time.Time{}
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodPost || r.URL.Path != "/api/v1/rental/project-commands" || r.Header.Get("Authorization") != "Bearer test" {
						t.Error("wrong lifecycle route, method or authentication")
					}
					var sent ProjectCommand
					if err := json.NewDecoder(r.Body).Decode(&sent); err != nil || sent != command {
						t.Error("lifecycle command changed in transit")
					}
					response.Success(w, result)
				}))
				defer server.Close()
				accepted, err := NewClient(server.URL).ExecuteProject(context.Background(), "Bearer test", command)
				if field == "valid" {
					if err != nil || accepted == nil || accepted.OperationID != command.OperationID {
						t.Fatalf("valid acknowledgement failed: %v", err)
					}
				} else {
					var appErr *apperrors.AppError
					if accepted != nil || !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadGateway {
						t.Fatalf("invalid acknowledgement accepted: %v", err)
					}
				}
			})
		}
	}
}

func TestProjectClientPreservesSupersededConflict(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Error(w, http.StatusConflict, "RENTAL_CONFLICT", "Lifecycle operation has been superseded")
	}))
	defer server.Close()
	_, err := NewClient(server.URL).ExecuteProject(context.Background(), "Bearer test", ProjectCommand{OperationID: uuid.New(), ProjectID: uuid.New(), Action: CloseProject})
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}
