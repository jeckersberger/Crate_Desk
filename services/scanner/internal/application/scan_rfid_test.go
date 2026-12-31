package application

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"github.com/rs/zerolog"
)

func TestRFIDGateUsesExactAuthenticatedLookupAndStableMovement(t *testing.T) {
	equipment, project := uuid.New(), uuid.New()
	lookups := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookups++
		if r.URL.EscapedPath() != "/api/v1/scan/resolve/TAG%3F01" {
			t.Errorf("lookup path=%s", r.URL.EscapedPath())
		}
		if r.Header.Get("Authorization") != "Bearer verified" || r.Header.Get("X-Tenant-ID") != "" || r.Header.Get("X-Internal-Service") != "" {
			t.Error("lookup authentication mismatch")
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": equipment, "name": "Tagged item"}})
	}))
	defer server.Close()
	core := &fakeRental{}
	svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, server.URL, zerolog.Nop(), core)
	gate := domain.RFIDGateEvent{EventID: uuid.NewString(), Direction: "out", ProjectID: &project,
		DetectedTags: []domain.RFIDRead{{EPC: "TAG?01"}, {EPC: "TAG?01"}}}
	for i := 0; i < 2; i++ {
		result, err := svc.ProcessRFIDGate(scanCtx, scanTenantID, scanUserID, gate, "Bearer verified")
		if err != nil || result.ProcessedCount != 1 || len(result.MatchedItems) != 1 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	}
	if lookups != 2 || len(core.accepted) != 1 || len(core.commands) != 2 || core.commands[0].Action != rental.Checkout || core.commands[0].EquipmentID != equipment {
		t.Fatal("RFID dedup did not preserve physical command")
	}
}

func TestRFIDGateRejectsInsufficientContractAndLookupFailures(t *testing.T) {
	for _, gate := range []domain.RFIDGateEvent{
		{Direction: "out", DetectedTags: []domain.RFIDRead{{EPC: "TAG"}}},
		{Direction: "out", EventID: uuid.NewString(), DetectedTags: []domain.RFIDRead{{EPC: "TAG"}}},
		{Direction: "wrong", EventID: uuid.NewString(), DetectedTags: []domain.RFIDRead{{EPC: "TAG"}}},
	} {
		core := &fakeRental{}
		svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, "", zerolog.Nop(), core)
		if _, err := svc.ProcessRFIDGate(scanCtx, scanTenantID, scanUserID, gate, "Bearer verified"); err == nil {
			t.Fatal("unsupported contract acknowledged")
		}
		if len(core.commands) != 0 {
			t.Fatal("invalid gate moved stock")
		}
	}
	for _, status := range []int{401, 403, 404, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		core := &fakeRental{}
		svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, server.URL, zerolog.Nop(), core)
		result, err := svc.ProcessRFIDGate(scanCtx, scanTenantID, scanUserID, domain.RFIDGateEvent{EventID: uuid.NewString(), Direction: "in", DetectedTags: []domain.RFIDRead{{EPC: "TAG"}}}, "Bearer verified")
		server.Close()
		if status == 404 {
			if err != nil || result.ProcessedCount != 0 || len(result.UnknownTags) != 1 {
				t.Fatalf("unknown tag result=%+v err=%v", result, err)
			}
		} else if err == nil {
			t.Fatalf("lookup status%d falsely acknowledged", status)
		}
		if len(core.commands) != 0 {
			t.Fatal("failed lookup moved stock")
		}
	}
}

func TestRFIDGateLeavesAmbiguousTagsToPeople(t *testing.T) {
	equipment := uuid.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/scan/resolve/TWICE" {
			w.WriteHeader(409)
			w.Write([]byte(`{"data":null,"error":{"code":"SCAN_AMBIGUOUS","message":"Bitte auswählen.","details":{"candidates":[{"id":"1"},{"id":"2"}]}}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": equipment, "name": "Item"}})
	}))
	defer server.Close()
	core := &fakeRental{}
	svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, server.URL, zerolog.Nop(), core)
	result, err := svc.ProcessRFIDGate(scanCtx, scanTenantID, scanUserID, domain.RFIDGateEvent{EventID: uuid.NewString(), Direction: "in", DetectedTags: []domain.RFIDRead{{EPC: "TWICE"}, {EPC: "ONCE"}}}, "Bearer verified")
	if err != nil || result.ProcessedCount != 1 || len(result.AmbiguousTags) != 1 || result.AmbiguousTags[0] != "TWICE" || len(core.commands) != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	_, err = NewSessionService(nil, zerolog.Nop(), server.URL).Resolve(scanCtx, scanTenantID, "TWICE", "Bearer verified", "", nil)
	known, ok := err.(*apperrors.AppError)
	if !ok || known.Code != "SCAN_AMBIGUOUS" || known.HTTPStatus != 409 || !strings.Contains(string(known.Details.(json.RawMessage)), "candidates") {
		t.Fatalf("candidates are lost: %+v", err)
	}
}

func TestAdhocBookingResolvesBarcodeAndUsesExistingAllocationCommand(t *testing.T) {
	equipment, project := uuid.New(), uuid.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/scan/resolve/BC-01" || r.URL.Query().Get("kind") != "barcode" || r.URL.Query().Get("project_id") != project.String() || r.Header.Get("Authorization") != "Bearer verified" {
			t.Error("incorrect barcode lookup")
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": equipment, "name": "Item"}})
	}))
	defer server.Close()
	core := &fakeRental{}
	svc := NewScanService(&mockScanEventRepo{}, &mockDeviceRepo{}, server.URL, zerolog.Nop(), core)
	event, err := svc.AdhocBooking(scanCtx, scanTenantID, scanUserID, AdhocBookingRequest{EventID: uuid.NewString(), Barcode: "BC-01", ProjectID: &project, Quantity: 2}, "Bearer verified")
	if err != nil {
		t.Fatal(err)
	}
	if core.commands[0].Action != rental.Checkout || core.commands[0].EquipmentID != equipment || core.commands[0].Quantity != 2 || event.Action != domain.ActionAdhocBooking {
		t.Fatal("adhoc did not submit allocated checkout")
	}
	core.err = apperrors.ErrConflict
	if _, err := svc.AdhocBooking(scanCtx, scanTenantID, scanUserID, AdhocBookingRequest{EventID: uuid.NewString(), EquipmentID: &equipment, ProjectID: &project}, "Bearer verified"); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("unallocated adhoc acknowledged: %v", err)
	}
}
