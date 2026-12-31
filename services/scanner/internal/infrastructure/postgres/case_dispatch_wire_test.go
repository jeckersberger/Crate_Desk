package postgres

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
)

// This optional cross-service gate consumes receipts emitted by the inventory
// PostgreSQL tests, avoiding hand-authored approximations of hashed Go JSON.
func TestCaseAuthorityWireAndFrozenHandover(t *testing.T) {
	path := os.Getenv("CASE_DISPATCH_WIRE")
	if path == "" {
		t.Skip("CASE_DISPATCH_WIRE points to genuine inventory receipts")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Checkout rental.CaseDispatchReceipt `json:"checkout"`
		Command  rental.CaseDispatchCommand `json:"checkout_command"`
		Partial  rental.CaseDispatchReceipt `json:"partial_return"`
		Items    rental.CaseDispatchReceipt `json:"items_returned"`
		Returned rental.CaseDispatchReceipt `json:"returned"`
	}
	if err = json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	var active *rental.CaseDispatchReceipt
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-owner" {
			t.Error("authorization not preserved")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": active})
	}))
	defer upstream.Close()
	f := photoTest(t)
	svc := application.NewScanService(NewScanEventRepo(f.pool), nil, upstream.URL, zerolog.Nop())
	ctx := context.Background()
	out := map[string]any{}
	for _, step := range []struct {
		name    string
		receipt *rental.CaseDispatchReceipt
	}{{"checkout", &wire.Checkout}, {"partial_return", &wire.Partial}, {"items_returned", &wire.Items}, {"returned", &wire.Returned}} {
		active = step.receipt
		c := wire.Command
		if active.Action == "return" {
			returned := active.Dispatch.ContainerReturned
			c = rental.CaseDispatchCommand{OperationID: active.OperationID, Action: "return", ExpectedRevision: active.Dispatch.Revision - 1, ContainerReturned: &returned, Returns: []rental.CaseDispatchReturn{}, ExpectedStockRevisions: []rental.TransferStockRevision{}}
			for _, m := range active.Movements {
				c.Returns = append(c.Returns, rental.CaseDispatchReturn{EquipmentID: m.EquipmentID, Quantity: m.Quantity, Disposition: m.Disposition, ToLocationID: m.Result.ToLocationID})
				c.ExpectedStockRevisions = append(c.ExpectedStockRevisions, rental.TransferStockRevision{EquipmentID: m.EquipmentID, ExpectedRevision: m.Before.StockRevision})
			}
		}
		result, err := svc.CaseDispatch(ctx, active.TenantID, active.ActorID, active.Dispatch.ID, c, "Bearer fixture-owner")
		if err != nil {
			t.Fatalf("%s authority wire rejected: %v", step.name, err)
		}
		out[step.name] = result
		out[step.name+"_command"] = c
		replay, err := svc.CaseDispatch(ctx, active.TenantID, active.ActorID, active.Dispatch.ID, c, "Bearer fixture-owner")
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(result)
		b, _ := json.Marshal(replay)
		if string(a) != string(b) {
			t.Fatal("wire replay changed")
		}
		if len(result.Events) > 0 {
			ids := []uuid.UUID{}
			for _, event := range result.Events {
				ids = append(ids, event.ID)
			}
			protocol, _, err := NewSessionRepo(f.pool).Finalize(ctx, active.TenantID, active.ActorID, uuid.New(), domain.FinalizeSession{SessionType: result.Events[0].Action, ProjectID: active.Dispatch.ProjectID, EventIDs: ids})
			if err != nil {
				t.Fatal(err)
			}
			out[step.name+"_protocol"] = protocol
		}
	}
	if output := os.Getenv("CASE_DISPATCH_SCANNER_WIRE"); output != "" {
		raw, err = json.MarshalIndent(out, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(output, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
