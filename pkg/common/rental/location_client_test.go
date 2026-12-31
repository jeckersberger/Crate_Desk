package rental

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientRequiresAcceptedPhysicalSelector(t *testing.T) {
	project, location, other := uuid.New(), uuid.New(), uuid.New()
	for _, tc := range []struct {
		name, action        string
		requested, accepted *uuid.UUID
		unassigned          bool
		revision            int64
		valid               bool
	}{
		{"checkout source", Checkout, &location, &location, false, 2, true},
		{"wrong checkout source", Checkout, &location, &other, false, 2, false},
		{"missing checkout source", Checkout, &location, nil, false, 2, false},
		{"explicit unassigned", Checkout, nil, nil, true, 2, true},
		{"wrong unassigned", Checkout, nil, &location, true, 2, false},
		{"old receipt cannot prove unassigned", Checkout, nil, nil, true, 0, false},
		{"checkin destination", Checkin, &location, &location, false, 2, true},
		{"wrong checkin destination", Checkin, &location, &other, false, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Command{OperationID: uuid.New(), Action: tc.action, ProjectID: &project, EquipmentID: uuid.New(), LocationID: tc.requested, SourceUnassigned: tc.unassigned, Quantity: 1}
			result := Result{OperationID: c.OperationID, Action: c.Action, Allocation: Allocation{ProjectID: project, EquipmentID: c.EquipmentID}, AcceptedAt: time.Now(), StockRevision: tc.revision}
			if c.Action == Checkout {
				result.FromLocationID = tc.accepted
			} else {
				result.ToLocationID = tc.accepted
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { response.Success(w, result) }))
			defer server.Close()
			_, err := NewClient(server.URL).Execute(context.Background(), "Bearer test", c)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}
