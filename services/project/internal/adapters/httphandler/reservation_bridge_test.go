package httphandler_test

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"net/http/httptest"
	"testing"
	"time"
)

func reservationRequest(h *testHarness, method, path string, body any, op uuid.UUID) *httptest.ResponseRecorder {
	req := testutil.NewJSONRequest(method, path, body)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	if op != uuid.Nil {
		req.Header.Set("Idempotency-Key", op.String())
	}
	return h.do(req)
}
func reservationAck(t *testing.T, w *httptest.ResponseRecorder) *domain.Reservation {
	t.Helper()
	var result struct {
		Data domain.Reservation `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return &result.Data
}
func reservationBody(project, equipment uuid.UUID) map[string]any {
	return map[string]any{"project_id": project, "equipment_id": equipment, "quantity": 2, "start_date": "2030-01-01", "end_date": "2030-01-01"}
}

func TestReservationCreateRetryConflictAndStableDates(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Reservations", "active")
	equipment, op := uuid.New(), uuid.New()
	body := reservationBody(p.ID, equipment)
	for i := 0; i < 2; i++ {
		w := reservationRequest(h, "POST", "/api/v1/reservations", body, op)
		testutil.AssertStatus(t, w, 201)
		ack := reservationAck(t, w)
		if ack.ID != uuid.NewSHA1(h.tenantID, []byte("reservation:"+op.String())) || ack.OperationID == nil || *ack.OperationID != op || ack.RentalRequirementID == nil || *ack.RentalRequirementID != ack.ID || ack.RentalRevision != 1 || ack.Status != "pending" || ack.ReconciliationRequired {
			t.Fatalf("invalid ack: %+v", ack)
		}
	}
	if len(h.reservRepo.reservations) != 1 || len(h.rentalCore.requirements) != 1 {
		t.Fatal("retry duplicated reservation")
	}
	cmd := h.rentalCore.requirementCommands[0]
	if cmd.EndsAt.Sub(cmd.StartsAt) != 24*time.Hour || cmd.Quantity != 2 || cmd.ExpectedRevision != 0 || h.rentalCore.auth != "Bearer "+h.adminToken() {
		t.Fatalf("wrong command: %+v", cmd)
	}
	body["quantity"] = 3
	testutil.AssertStatus(t, reservationRequest(h, "POST", "/api/v1/reservations", body, op), 409)
	if len(h.rentalCore.requirementCommands) != 2 {
		t.Fatal("changed payload reached core")
	}
}

func TestReservationAcceptedCoreProjectionFailureRetryAndSuperseded(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Retry", "active")
	op := uuid.New()
	body := reservationBody(p.ID, uuid.New())
	h.reservRepo.saveErr = apperrors.New("DB_FAILURE", "projection failed", 503)
	testutil.AssertStatus(t, reservationRequest(h, "POST", "/api/v1/reservations", body, op), 503)
	if len(h.reservRepo.operations) != 1 || len(h.reservRepo.reservations) != 0 || len(h.rentalCore.requirements) != 1 {
		t.Fatal("core acceptance or durable preparation missing")
	}
	h.reservRepo.saveErr = nil
	w := reservationRequest(h, "POST", "/api/v1/reservations", body, op)
	testutil.AssertStatus(t, w, 201)
	ack := reservationAck(t, w)
	if h.rentalCore.requirementCommands[0] != h.rentalCore.requirementCommands[1] {
		t.Fatal("retry recalculated immutable revision")
	}
	path := "/api/v1/reservations/" + ack.ID.String() + "/status"
	confirm := uuid.New()
	w = reservationRequest(h, "PATCH", path, map[string]any{"status": "confirmed"}, confirm)
	testutil.AssertStatus(t, w, 200)
	confirmed := reservationAck(t, w)
	if confirmed.RentalRevision != 2 || confirmed.AllocationID == nil || *confirmed.OperationID != confirm {
		t.Fatal("confirmation ack invalid")
	}
	testutil.AssertStatus(t, reservationRequest(h, "POST", "/api/v1/reservations", body, op), 409)
	if h.reservRepo.reservations[ack.ID].Status != "confirmed" {
		t.Fatal("old replay overwrote later state")
	}
	cancel := uuid.New()
	w = reservationRequest(h, "DELETE", "/api/v1/reservations/"+ack.ID.String(), nil, cancel)
	testutil.AssertStatus(t, w, 200)
	if got := reservationAck(t, w); got.Status != "cancelled" || got.RentalRevision != 3 {
		t.Fatalf("cancel ack: %+v", got)
	}
	testutil.AssertStatus(t, reservationRequest(h, "PATCH", path, map[string]any{"status": "confirmed"}, confirm), 409)
	if len(h.reservRepo.reservations) != 1 {
		t.Fatal("cancel discarded history")
	}
}

func TestReservationStatusFailureRetryFreezesRevision(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Status retry", "active")
	w := reservationRequest(h, "POST", "/api/v1/reservations", reservationBody(p.ID, uuid.New()), uuid.New())
	testutil.AssertStatus(t, w, 201)
	id := reservationAck(t, w).ID
	op := uuid.New()
	path := "/api/v1/reservations/" + id.String() + "/status"
	h.reservRepo.saveErr = apperrors.New("DB_FAILURE", "projection failed", 503)
	testutil.AssertStatus(t, reservationRequest(h, "PATCH", path, map[string]any{"status": "confirmed"}, op), 503)
	h.reservRepo.saveErr = nil
	testutil.AssertStatus(t, reservationRequest(h, "PATCH", path, map[string]any{"status": "confirmed"}, op), 200)
	commands := h.rentalCore.requirementCommands
	if commands[1] != commands[2] || commands[2].ExpectedRevision != 1 || h.reservRepo.reservations[id].RentalRevision != 2 {
		t.Fatal("status retry advanced revision or changed command")
	}
	// Action/path is part of the request hash, even with an otherwise valid key.
	testutil.AssertStatus(t, reservationRequest(h, "DELETE", "/api/v1/reservations/"+id.String(), nil, op), 409)
}

func TestReservationReconciliationAndAuthoritativeRead(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Legacy", "active")
	id := uuid.New()
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	legacy := &domain.Reservation{ID: id, TenantID: h.tenantID, ProjectID: p.ID, EquipmentID: uuid.New(), Quantity: 3, StartDate: start, EndDate: start, Status: "cancelled"}
	h.reservRepo.reservations[id] = legacy
	w := reservationRequest(h, "GET", "/api/v1/reservations/"+id.String(), nil, uuid.Nil)
	testutil.AssertStatus(t, w, 200)
	if !reservationAck(t, w).ReconciliationRequired || len(h.rentalCore.requirementCommands) != 0 {
		t.Fatal("legacy read automatically booked history")
	}
	op := uuid.New()
	w = reservationRequest(h, "PATCH", "/api/v1/reservations/"+id.String()+"/status", map[string]any{"status": "confirmed"}, op)
	testutil.AssertStatus(t, w, 200)
	ack := reservationAck(t, w)
	if ack.ID != id || ack.RentalRevision != 1 || ack.ReconciliationRequired {
		t.Fatalf("legacy identity lost: %+v", ack)
	}
	stored, _ := h.reservRepo.FindOperation(context.Background(), h.tenantID, op)
	if stored.Original.Status != "cancelled" || stored.Original.Quantity != 3 || stored.Original.RentalRequirementID != nil {
		t.Fatal("legacy original payload not retained")
	}
	h.reservRepo.reservations[id].Status = "pending"
	w = reservationRequest(h, "GET", "/api/v1/reservations/"+id.String(), nil, uuid.Nil)
	testutil.AssertStatus(t, w, 200)
	if reservationAck(t, w).Status != "confirmed" {
		t.Fatal("stale projection overrode core")
	}
	h.rentalCore.err = apperrors.New("RENTAL_UNAVAILABLE", "offline", 503)
	testutil.AssertStatus(t, reservationRequest(h, "GET", "/api/v1/reservations/"+id.String(), nil, uuid.Nil), 503)
}

func TestReservationValidationFiltersAndTenantIsolation(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("A", "active")
	other := h.seedProject("B", "active")
	body := reservationBody(p.ID, uuid.New())
	testutil.AssertStatus(t, reservationRequest(h, "POST", "/api/v1/reservations", body, uuid.Nil), 400)
	body["quantity"] = -1
	testutil.AssertStatus(t, reservationRequest(h, "POST", "/api/v1/reservations", body, uuid.New()), 400)
	body["quantity"] = 1
	foreign := uuid.New()
	body["project_id"] = foreign
	testutil.AssertStatus(t, reservationRequest(h, "POST", "/api/v1/reservations", body, uuid.New()), 404)
	testutil.AssertStatus(t, reservationRequest(h, "GET", "/api/v1/reservations?project_id="+foreign.String(), nil, uuid.Nil), 404)
	for _, filter := range []string{"project_id=bad", "equipment_id=bad", "project_id="} {
		testutil.AssertStatus(t, reservationRequest(h, "GET", "/api/v1/reservations?"+filter, nil, uuid.Nil), 400)
	}
	equipment := uuid.New()
	for _, project := range []uuid.UUID{p.ID, other.ID} {
		testutil.AssertStatus(t, reservationRequest(h, "POST", "/api/v1/reservations", reservationBody(project, equipment), uuid.New()), 201)
	}
	w := reservationRequest(h, "GET", "/api/v1/reservations?project_id="+p.ID.String()+"&equipment_id="+equipment.String(), nil, uuid.Nil)
	testutil.AssertStatus(t, w, 200)
	var rows struct {
		Data []domain.Reservation `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows.Data) != 1 || rows.Data[0].ProjectID != p.ID {
		t.Fatalf("project filter leaked: %+v", rows)
	}
	h.rentalCore.requirements = map[uuid.UUID]rental.Requirement{}
	testutil.AssertStatus(t, reservationRequest(h, "GET", "/api/v1/reservations", nil, uuid.Nil), 503)
}

func TestRequirementAllocationCannotBeRemovedAsManual(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Named allocation", "active")
	id, requirement := uuid.New(), uuid.New()
	h.rentalCore.allocations = []rental.Allocation{{ID: id, ProjectID: p.ID, EquipmentID: uuid.New(), RequirementID: &requirement, SourceKind: "reservation"}}
	testutil.AssertStatus(t, reservationRequest(h, "DELETE", "/api/v1/projects/"+p.ID.String()+"/equipment/"+id.String(), nil, uuid.New()), 409)
	if len(h.rentalCore.commands) != 0 {
		t.Fatal("requirement allocation released manually")
	}
	h.rentalCore.allocations[0].RequirementID = nil
	h.rentalCore.allocations[0].SourceKind = "manual"
	testutil.AssertStatus(t, reservationRequest(h, "DELETE", "/api/v1/projects/"+p.ID.String()+"/equipment/"+id.String(), nil, uuid.New()), 204)
	if h.rentalCore.commands[0].AllocationID == nil || *h.rentalCore.commands[0].AllocationID != id {
		t.Fatal("manual release omitted allocation selector")
	}
}

func TestPacklistQueryFilterIsProjectScoped(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Filtered", "active")
	other := h.seedProject("Other", "active")
	for _, id := range []uuid.UUID{p.ID, other.ID} {
		h.packlistRepo.seedPacklist(&domain.Packlist{ID: uuid.New(), ProjectID: id, TenantID: h.tenantID, Name: "List"})
	}
	w := reservationRequest(h, "GET", "/api/v1/packlists?project_id="+p.ID.String(), nil, uuid.Nil)
	testutil.AssertStatus(t, w, 200)
	var rows struct {
		Data []domain.Packlist `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows.Data) != 1 || rows.Data[0].ProjectID != p.ID {
		t.Fatal("packlist project filter ignored")
	}
	testutil.AssertStatus(t, reservationRequest(h, "GET", "/api/v1/packlists?project_id="+uuid.NewString(), nil, uuid.Nil), 404)
}

func TestCreateReservation_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Res Project", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("POST", "/api/v1/reservations", map[string]any{
		"operation_id": uuid.New(),
		"project_id":   p.ID.String(),
		"equipment_id": uuid.New().String(),
		"quantity":     2,
		"start_date":   time.Now().Format("2006-01-02"),
		"end_date":     time.Now().Add(48 * time.Hour).Format("2006-01-02"),
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

func TestCreateReservation_EndBeforeStart(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Res Project", domain.ProjectStatusConfirmed)

	req := testutil.NewJSONRequest("POST", "/api/v1/reservations", map[string]any{
		"operation_id": uuid.New(),
		"project_id":   p.ID.String(),
		"equipment_id": uuid.New().String(),
		"quantity":     1,
		"start_date":   "2026-06-10",
		"end_date":     "2026-06-05",
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCreateReservation_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("POST", "/api/v1/reservations", map[string]any{})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestListReservations_Success(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/reservations", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestGetReservation_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/reservations/"+uuid.New().String(), nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestUpdateReservationStatus_Success(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Res Project", domain.ProjectStatusConfirmed)

	rID := uuid.New()
	h.reservRepo.mu.Lock()
	h.reservRepo.reservations[rID] = &domain.Reservation{
		ID:          rID,
		TenantID:    h.tenantID,
		ProjectID:   p.ID,
		EquipmentID: uuid.New(),
		Quantity:    1,
		StartDate:   time.Now(),
		EndDate:     time.Now().Add(24 * time.Hour),
		Status:      domain.ReservationStatusPending,
		CreatedAt:   time.Now(),
	}
	h.reservRepo.mu.Unlock()

	req := testutil.NewJSONRequest("PATCH", "/api/v1/reservations/"+rID.String()+"/status", map[string]any{
		"operation_id": uuid.New(),
		"status":       domain.ReservationStatusConfirmed,
	})
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}
