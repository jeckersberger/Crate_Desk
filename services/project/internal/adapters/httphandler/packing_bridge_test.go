package httphandler_test

import (
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"net/http/httptest"
	"strings"
	"testing"
)

func packingFixture(t *testing.T) (*testHarness, *domain.Packlist, rental.Allocation) {
	t.Helper()
	h := newTestHarness()
	p := h.seedProject("Packing", domain.ProjectStatusActive)
	header := &domain.Packlist{ID: uuid.New(), ProjectID: p.ID, TenantID: h.tenantID, Name: "Main", Status: "draft", Revision: 1}
	h.packlistRepo.seedPacklist(header)
	a := rental.Allocation{ID: uuid.New(), ProjectID: p.ID, EquipmentID: uuid.New(), Quantity: 3, Status: "allocated", SourceKind: "manual"}
	h.rentalCore.allocations = []rental.Allocation{a}
	return h, header, a
}
func packingRequest(t *testing.T, h *testHarness, method, path string, body any, key uuid.UUID, want int) *httptest.ResponseRecorder {
	t.Helper()
	req := testutil.NewJSONRequest(method, "/api/v1/packlists"+path, body)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	if key != uuid.Nil {
		req.Header.Set("Idempotency-Key", key.String())
	}
	w := h.do(req)
	if w.Code != want {
		t.Fatalf("%s %s: want%d got%d %s", method, path, want, w.Code, w.Body.String())
	}
	return w
}
func packingACK(t *testing.T, w *httptest.ResponseRecorder) *domain.PacklistItem {
	t.Helper()
	var envelope struct {
		Data domain.PacklistItem `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return &envelope.Data
}
func TestPackingBridgeMovementRetryAndAuthoritativeCounters(t *testing.T) {
	h, pl, a := packingFixture(t)
	base := "/" + pl.ID.String()
	bind := uuid.New()
	item := packingACK(t, packingRequest(t, h, "POST", base+"/items", map[string]any{"allocation_id": a.ID}, bind, 201))
	if item.ID != uuid.NewSHA1(h.tenantID, []byte("packitem:"+bind.String())) || item.PackingRevision != 1 || item.QuantityPlanned != 3 {
		t.Fatalf("bad bind %+v", item)
	}
	packingRequest(t, h, "POST", base+"/items", map[string]any{"allocation_id": a.ID}, bind, 201)
	packingRequest(t, h, "POST", base+"/items", map[string]any{"allocation_id": uuid.New()}, bind, 409)
	path := base + "/items/" + item.ID.String()
	packingRequest(t, h, "POST", path+"/movements", map[string]any{"action": "checkout", "quantity": 1}, uuid.New(), 409)
	packedKey := uuid.New()
	packed := map[string]any{"quantity_packed": 3, "expected_revision": 1}
	packingRequest(t, h, "PATCH", path+"/packed", packed, packedKey, 200)
	checkout := uuid.New()
	packingRequest(t, h, "POST", path+"/movements", map[string]any{"action": "checkout", "quantity": 3}, checkout, 200)
	packingRequest(t, h, "POST", path+"/movements", map[string]any{"action": "checkin", "quantity": 1, "disposition": "serviceable"}, uuid.New(), 200)
	damaged := uuid.New()
	body := map[string]any{"action": "checkin", "quantity": 1, "disposition": "damaged"}
	packingRequest(t, h, "POST", path+"/movements", body, damaged, 200)
	packingRequest(t, h, "POST", path+"/movements", body, damaged, 200)
	line := h.rentalCore.packingLines[item.ID]
	if line.Allocation.Outstanding != 1 || line.Allocation.Returned != 1 || line.Allocation.ReturnedDamaged != 1 {
		t.Fatalf("duplicate movement %+v", line)
	}
	packingRequest(t, h, "POST", path+"/movements", map[string]any{"action": "checkin", "quantity": 2}, uuid.New(), 409)
	w := packingRequest(t, h, "GET", base+"/items", nil, uuid.Nil, 200)
	if !strings.Contains(w.Body.String(), `"status":"partial_return"`) {
		t.Fatal(w.Body.String())
	}
	if h.rentalCore.auth != "Bearer "+h.adminToken() {
		t.Fatal("bearer not forwarded")
	}
	if h.rentalCore.allocations[0].Quantity != 3 {
		t.Fatal("binding changed capacity")
	}
}
func TestPackingBridgeAcceptedCoreLocalFailureAndSupersededReplay(t *testing.T) {
	h, pl, a := packingFixture(t)
	base := "/" + pl.ID.String()
	op := uuid.New()
	body := map[string]any{"allocation_id": a.ID}
	h.packlistRepo.saveErr = apperrors.New("FAIL", "local unavailable", 503)
	packingRequest(t, h, "POST", base+"/items", body, op, 503)
	if len(h.rentalCore.packingLines) != 1 || len(h.packlistRepo.items) != 0 || len(h.packlistRepo.operations) != 1 {
		t.Fatal("accept/journal ordering broken")
	}
	h.packlistRepo.saveErr = nil
	item := packingACK(t, packingRequest(t, h, "POST", base+"/items", body, op, 201))
	path := base + "/items/" + item.ID.String()
	packed := uuid.New()
	packingRequest(t, h, "PATCH", path+"/packed", map[string]any{"quantity_packed": 2, "expected_revision": 1}, packed, 200)
	packingRequest(t, h, "POST", base+"/items", body, op, 409)
	packingRequest(t, h, "PATCH", path+"/packed", map[string]any{"quantity_packed": 3, "expected_revision": 2}, uuid.New(), 200)
	packingRequest(t, h, "PATCH", path+"/packed", map[string]any{"quantity_packed": 2, "expected_revision": 1}, packed, 409)
	move := uuid.New()
	m := map[string]any{"action": "checkout", "quantity": 2}
	h.packlistRepo.saveErr = apperrors.New("FAIL", "local unavailable", 503)
	packingRequest(t, h, "POST", path+"/movements", m, move, 503)
	h.packlistRepo.saveErr = nil
	packingRequest(t, h, "POST", path+"/movements", m, move, 200)
	if h.rentalCore.packingLines[item.ID].Allocation.CheckedOut != 2 {
		t.Fatal("accepted movement repeated")
	}
}
func TestPackingBindExistingCheckoutAndExplicitLegacyReconciliation(t *testing.T) {
	h, pl, a := packingFixture(t)
	a.CheckedOut = 2
	a.Returned = 2
	h.rentalCore.allocations[0] = a
	legacy := &domain.PacklistItem{ID: uuid.New(), PacklistID: pl.ID, EquipmentID: a.EquipmentID, QuantityPlanned: 90, QuantityPacked: 80, QuantityReturned: 70, Status: "damaged", Damaged: true, Notes: "original"}
	h.packlistRepo.seedItem(legacy)
	op := uuid.New()
	path := "/" + pl.ID.String() + "/items/" + legacy.ID.String() + "/reconcile"
	item := packingACK(t, packingRequest(t, h, "POST", path, map[string]any{"allocation_id": a.ID}, op, 200))
	if item.ID != legacy.ID || item.QuantityPacked != 2 || item.QuantityReturned != 2 || item.QuantityDamaged != 0 || item.Status != "partial_return" {
		t.Fatalf("legacy flags inferred movement %+v", item)
	}
	stored := h.packlistRepo.operations[h.tenantID.String()+op.String()]
	if stored.Original.QuantityReturned != 70 || !stored.Original.Damaged || stored.Original.Notes != "original" {
		t.Fatal("original legacy snapshot lost")
	}
	if h.rentalCore.packingCommands[0].QuantityPacked != 0 {
		t.Fatal("bind must let core derive packed count")
	}
}
func TestPackingStrictBodyMembershipAndUnavailable(t *testing.T) {
	h, pl, a := packingFixture(t)
	base := "/" + pl.ID.String()
	key := uuid.New()
	for _, body := range []string{`{"allocation_id":"` + a.ID.String() + `","quantity_packed":0}`, `{"allocation_id":"` + a.ID.String() + `"} {}`, `{"equipment_id":"` + a.EquipmentID.String() + `","quantity_planned":3}`} {
		req := httptest.NewRequest("POST", "/api/v1/packlists"+base+"/items", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+h.adminToken())
		req.Header.Set("Idempotency-Key", key.String())
		testutil.AssertStatus(t, h.do(req), 400)
	}
	other := &domain.Packlist{ID: uuid.New(), ProjectID: pl.ProjectID, TenantID: h.tenantID}
	h.packlistRepo.seedPacklist(other)
	foreign := &domain.PacklistItem{ID: uuid.New(), PacklistID: other.ID, EquipmentID: a.EquipmentID}
	h.packlistRepo.seedItem(foreign)
	packingRequest(t, h, "PATCH", base+"/items/"+foreign.ID.String()+"/returned", map[string]any{"quantity_returned": 1}, uuid.Nil, 404)
	packingRequest(t, h, "POST", base+"/items/"+foreign.ID.String()+"/reconcile", map[string]any{"allocation_id": a.ID}, uuid.New(), 404)
	h.packlistRepo.lists[pl.ID].TenantID = uuid.New()
	packingRequest(t, h, "GET", base+"/items", nil, uuid.Nil, 404)
	h.packlistRepo.lists[pl.ID].TenantID = h.tenantID
	h.rentalCore.err = apperrors.New("CORE", "unavailable", 503)
	packingRequest(t, h, "GET", base+"/items", nil, uuid.Nil, 503)
	if len(h.rentalCore.packingCommands) != 0 {
		t.Fatal("invalid requests called core")
	}
}
func TestPackingHeaderGateCrashRecoveryAndHistory(t *testing.T) {
	h, pl, _ := packingFixture(t)
	path := "/" + pl.ID.String() + "/status"
	closeKey := uuid.New()
	closeBody := map[string]any{"status": "complete"}
	h.packlistRepo.saveErr = apperrors.New("FAIL", "write unavailable", 503)
	packingRequest(t, h, "PATCH", path, closeBody, closeKey, 503)
	if h.rentalCore.packingLifecycle[closeKey].State != "closed" || h.packlistRepo.lists[pl.ID].Status != "draft" {
		t.Fatal("close not accepted before failed local write")
	}
	h.packlistRepo.saveErr = nil
	packingRequest(t, h, "PATCH", path, closeBody, closeKey, 200)
	packingRequest(t, h, "PATCH", path, closeBody, closeKey, 200)
	packingRequest(t, h, "POST", "/"+pl.ID.String()+"/items", map[string]any{"allocation_id": h.rentalCore.allocations[0].ID}, uuid.New(), 409)
	packingRequest(t, h, "PATCH", path, map[string]any{"status": "packing"}, uuid.New(), 200)
	packingRequest(t, h, "PATCH", path, closeBody, closeKey, 409)
	if h.packlistRepo.lists[pl.ID].Status != "packing" {
		t.Fatal("stale close replay overwrote new state")
	}
	legacy := &domain.PacklistItem{ID: uuid.New(), PacklistID: pl.ID, EquipmentID: uuid.New()}
	h.packlistRepo.seedItem(legacy)
	prior := len(h.rentalCore.packingLifecycleCommands)
	packingRequest(t, h, "PATCH", path, closeBody, uuid.New(), 409)
	if len(h.rentalCore.packingLifecycleCommands) != prior {
		t.Fatal("legacy material passed core gate")
	}
}
func TestPackingRemovePreservesCoreHistoryAndHidesNormalRows(t *testing.T) {
	h, pl, a := packingFixture(t)
	base := "/" + pl.ID.String()
	item := packingACK(t, packingRequest(t, h, "POST", base+"/items", map[string]any{"allocation_id": a.ID}, uuid.New(), 201))
	removed := packingACK(t, packingRequest(t, h, "DELETE", base+"/items/"+item.ID.String(), map[string]any{"expected_revision": 1}, uuid.New(), 200))
	if removed.Status != "removed" || removed.PackingRevision != 2 || h.packlistRepo.items[item.ID] == nil {
		t.Fatalf("history lost %+v", removed)
	}
	w := packingRequest(t, h, "GET", base+"/items", nil, uuid.Nil, 200)
	if strings.Contains(w.Body.String(), item.ID.String()) {
		t.Fatal("removed row visible")
	}
}

func TestPackingHeaderCreateStableKeyAndProjectScope(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Headers", domain.ProjectStatusActive)
	op := uuid.New()
	body := map[string]any{"project_id": p.ID, "name": "Main"}
	first := packingRequest(t, h, "POST", "", body, op, 201)
	second := packingRequest(t, h, "POST", "", body, op, 201)
	if first.Body.String() != second.Body.String() || len(h.packlistRepo.lists) != 1 {
		t.Fatal("header retry created another resource")
	}
	packingRequest(t, h, "POST", "", map[string]any{"project_id": p.ID, "name": "Other"}, op, 409)
	packingRequest(t, h, "POST", "", body, uuid.Nil, 400)
	foreign := h.seedProject("Foreign", domain.ProjectStatusActive)
	foreign.TenantID = uuid.New()
	packingRequest(t, h, "GET", "?project_id="+foreign.ID.String(), nil, uuid.Nil, 404)
	packingRequest(t, h, "GET", "?project_id=invalid", nil, uuid.Nil, 400)
	p.Status = domain.ProjectStatusCompleted
	packingRequest(t, h, "POST", "", body, uuid.New(), 409)
}
func TestPackingUnmappedRowsAndMissingCoreFailClosed(t *testing.T) {
	h, pl, a := packingFixture(t)
	base := "/" + pl.ID.String()
	legacy := &domain.PacklistItem{ID: uuid.New(), PacklistID: pl.ID, EquipmentID: a.EquipmentID, QuantityPlanned: 3, Status: "planned"}
	h.packlistRepo.seedItem(legacy)
	w := packingRequest(t, h, "GET", base+"/items", nil, uuid.Nil, 200)
	if !strings.Contains(w.Body.String(), `"reconciliation_required":true`) {
		t.Fatal("legacy row silently authoritative")
	}
	allocation := a.ID
	legacy.AllocationID = &allocation
	packingRequest(t, h, "GET", base+"/items", nil, uuid.Nil, 503)
	noCore := newTestHarness(nil)
	project := noCore.seedProject("Missing core", domain.ProjectStatusActive)
	header := &domain.Packlist{ID: uuid.New(), ProjectID: project.ID, TenantID: noCore.tenantID, Status: "draft"}
	noCore.packlistRepo.seedPacklist(header)
	packingRequest(t, noCore, "GET", "/"+header.ID.String()+"/items", nil, uuid.Nil, 503)
	packingRequest(t, noCore, "PATCH", "/"+header.ID.String()+"/status", map[string]any{"status": "complete"}, uuid.New(), 503)
}
