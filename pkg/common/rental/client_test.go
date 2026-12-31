package rental

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

func TestClientRequiresMatchingOperationAcknowledgement(t *testing.T) {
	project := uuid.New()
	command := Command{OperationID: uuid.New(), Action: Checkout, EquipmentID: uuid.New(), ProjectID: &project, Quantity: 1}
	for _, valid := range []bool{true, false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test" || r.URL.Path != "/api/v1/rental/commands" {
				t.Error("missing authentication or wrong command route")
			}
			id := command.OperationID
			if !valid {
				id = uuid.New()
			}
			response.Success(w, Result{OperationID: id, Action: command.Action, Allocation: Allocation{ProjectID: project, EquipmentID: command.EquipmentID}, AcceptedAt: time.Now()})
		}))
		_, err := NewClient(server.URL).Execute(context.Background(), "Bearer test", command)
		server.Close()
		if valid && err != nil {
			t.Fatal(err)
		}
		if !valid && err == nil {
			t.Fatal("unrelated operation acknowledgement accepted")
		}
	}
}

func TestClientPreservesConflictAndRetriesUnavailableResponses(t *testing.T) {
	for _, status := range []int{http.StatusConflict, http.StatusUnauthorized, http.StatusServiceUnavailable, http.StatusFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				response.Error(w, status, "STOCK_CONFLICT", "Insufficient stock")
			}))
			defer server.Close()
			_, err := NewClient(server.URL).Execute(context.Background(), "Bearer test", Command{})
			var appErr *apperrors.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("expected typed error, got %v", err)
			}
			want := status
			if status >= 500 || status == http.StatusFound {
				want = http.StatusServiceUnavailable
			}
			if appErr.HTTPStatus != want {
				t.Fatalf("expected %d, got %d", want, appErr.HTTPStatus)
			}
		})
	}
}

func TestClientRejectsMalformedSuccessAndUnconfiguredBackend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"data":null,"error":null}`)) }))
	defer server.Close()
	for _, base := range []string{server.URL, "", "ftp://localhost", "https://user:password@example.test"} {
		if _, err := NewClient(base).ListProject(context.Background(), "Bearer test", uuid.New()); err == nil {
			t.Fatal("expected missing/invalid backend acknowledgement to fail")
		}
	}
}
