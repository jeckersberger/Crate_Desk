package httphandler_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func (m *mockProjectRepo) ShiftReservations(_ context.Context, _, _ uuid.UUID, moved []rental.Requirement) error {
	m.shifted = append(m.shifted, moved...)
	return nil
}

func (m *mockRentalCore) ExecutePeriod(_ context.Context, _ string, c rental.PeriodCommand) (*rental.PeriodResult, error) {
	m.periodCommands = append(m.periodCommands, c)
	if m.err != nil {
		return nil, m.err
	}
	if m.period != nil {
		return m.period, nil
	}
	return &rental.PeriodResult{OperationID: c.OperationID, ProjectID: c.ProjectID, Accepted: true, Moved: 2, Kept: 1, AcceptedAt: time.Now(),
		Requirements: []rental.Requirement{{ID: uuid.New(), ProjectID: c.ProjectID, Kind: rental.RequirementReservation}}}, nil
}

func TestChangedProjectTimesTakeTheMaterialAlong(t *testing.T) {
	h := newTestHarness()
	p, other := h.seedProject("Umzug", "active"), h.seedProject("Stadtfest", "active")
	path := "/api/v1/projects/" + p.ID.String()
	// Without new times the rental core is not even asked.
	testutil.AssertStatus(t, reservationRequest(h, "PUT", path, map[string]any{"name": "Umzug 2"}, uuid.Nil), 200)
	if len(h.rentalCore.periodCommands) != 0 {
		t.Fatal("material moved without a reason")
	}
	body := map[string]any{"start_at": "2030-05-01T10:00:00+02:00", "end_at": "2030-05-03T12:00:00+02:00"}
	w := reservationRequest(h, "PUT", path, body, uuid.Nil)
	testutil.AssertStatus(t, w, 200)
	var saved struct {
		Data struct {
			StartDate, EndDate, EndAt string
			Material                  struct{ Moved, Kept int }
		}
	}
	raw := strings.NewReplacer("start_date", "StartDate", "end_date", "EndDate", "end_at", "EndAt").Replace(w.Body.String())
	if err := json.Unmarshal([]byte(raw), &saved); err != nil || saved.Data.StartDate != "2030-05-01T00:00:00Z" || saved.Data.EndDate != "2030-05-03T00:00:00Z" ||
		saved.Data.EndAt != "2030-05-03T10:00:00Z" || saved.Data.Material.Moved != 2 || saved.Data.Material.Kept != 1 || len(h.projectRepo.shifted) != 1 {
		t.Fatalf("%v %s", err, w.Body)
	}
	from, until := time.Date(2030, 5, 3, 14, 0, 0, 0, rental.Berlin), time.Date(2030, 5, 4, 10, 0, 0, 0, rental.Berlin)
	h.rentalCore.period = &rental.PeriodResult{Conflicts: []rental.PeriodConflict{{EquipmentID: uuid.New(), EquipmentName: "Nebelmaschine", Missing: 1, BufferHours: 2,
		Bookings: []rental.PeriodBooking{{ProjectID: other.ID, StartsAt: &from, EndsAt: &until, Quantity: 1}}}}}
	body["end_at"] = "2030-05-03T16:00:00+02:00"
	w = reservationRequest(h, "PUT", path, body, uuid.Nil)
	testutil.AssertStatus(t, w, 409)
	for _, want := range []string{"PERIOD_CONFLICT", "Nebelmaschine (es fehlt 1) ist für „Stadtfest“ gebucht: 03.05.2030, 14:00 Uhr bis 04.05.2030, 10:00 Uhr, danach 2 Stunden Vorbereitung.", `"details":{"conflicts":[`, `"project_name":"Stadtfest"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %s in %s", want, w.Body)
		}
	}
	h.rentalCore.period, h.rentalCore.err = nil, apperrors.New("RENTAL_UNAVAILABLE", "x", 503)
	body["end_at"] = "2030-05-03T17:00:00+02:00"
	w = reservationRequest(h, "PUT", path, body, uuid.Nil)
	testutil.AssertStatus(t, w, 503)
	if !strings.Contains(w.Body.String(), "noch einmal speichern") {
		t.Fatal(w.Body)
	}
}

func TestReservationWithItsOwnPeriod(t *testing.T) {
	h := newTestHarness()
	p := h.seedProject("Eigener Zeitraum", "active")
	setup := p.StartDate.AddDate(0, 0, -1)
	p.SetupDate = &setup
	// Without a period the reservation covers the project including setup.
	w := reservationRequest(h, "POST", "/api/v1/reservations", map[string]any{"project_id": p.ID, "equipment_id": uuid.New(), "quantity": 1}, uuid.New())
	testutil.AssertStatus(t, w, 201)
	created := reservationAck(t, w)
	if !created.StartsAt.Equal(rental.DayStart(setup)) || !created.EndsAt.Equal(rental.DayEnd(*p.EndDate)) || !created.StartDate.Equal(rental.Day(created.StartsAt)) {
		t.Fatalf("%+v", created)
	}
	path := "/api/v1/reservations/" + created.ID.String()
	testutil.AssertStatus(t, reservationRequest(h, "PATCH", path+"/status", map[string]any{"status": "confirmed"}, uuid.New()), 200)
	w = reservationRequest(h, "PATCH", path+"/period", map[string]any{"starts_at": "2030-01-02T08:00:00+01:00", "ends_at": "2030-01-02T12:30:00+01:00"}, uuid.New())
	testutil.AssertStatus(t, w, 200)
	changed := reservationAck(t, w)
	if changed.Status != "confirmed" || changed.RentalRevision != 3 || changed.EndsAt.Format(time.RFC3339) != "2030-01-02T11:30:00Z" || changed.EndDate.Format(time.DateOnly) != "2030-01-02" {
		t.Fatalf("%+v", changed)
	}
	testutil.AssertStatus(t, reservationRequest(h, "PATCH", path+"/period", map[string]any{"starts_at": "2030-01-02T08:00:00+01:00", "ends_at": "2030-01-02T08:00:00+01:00"}, uuid.New()), 400)
	for _, role := range []string{"user", "viewer"} {
		req := testutil.NewJSONRequest("PATCH", path+"/period", map[string]any{"start_date": "2030-01-02", "end_date": "2030-01-02"})
		req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(h.userID, h.tenantID, role+"@test.de", role))
		req.Header.Set("Idempotency-Key", uuid.NewString())
		testutil.AssertStatus(t, h.do(req), 403)
	}
	testutil.AssertStatus(t, reservationRequest(h, "PATCH", path+"/status", map[string]any{"status": "cancelled"}, uuid.New()), 200)
	testutil.AssertStatus(t, reservationRequest(h, "PATCH", path+"/period", map[string]any{"start_date": "2030-01-02", "end_date": "2030-01-02"}, uuid.New()), 409)
}
