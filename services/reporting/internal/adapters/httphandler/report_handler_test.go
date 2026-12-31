package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/application"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

type reportSource struct {
	revenue     []domain.CustomerRevenue
	names       map[uuid.UUID]string
	billing     []domain.ProjectBilling
	equipment   domain.EquipmentRevenue
	projects    []domain.Project
	usage       []domain.EquipmentUsage
	outstanding []domain.OutstandingRental
	repairs     []domain.RepairCost
	projectErr  error
}

func (s *reportSource) CustomerRevenue(context.Context, string, string, string) ([]domain.CustomerRevenue, error) {
	return s.revenue, nil
}
func (s *reportSource) CustomerNames(context.Context, string) (map[uuid.UUID]string, error) {
	return s.names, nil
}
func (s *reportSource) ProjectBilling(context.Context, string) ([]domain.ProjectBilling, error) {
	return s.billing, nil
}
func (s *reportSource) EquipmentRevenue(context.Context, string, string, string) (*domain.EquipmentRevenue, error) {
	return &s.equipment, nil
}
func (s *reportSource) Projects(context.Context, string) ([]domain.Project, error) {
	return s.projects, s.projectErr
}
func (s *reportSource) EquipmentUsage(context.Context, string, string, string) ([]domain.EquipmentUsage, error) {
	return s.usage, nil
}
func (s *reportSource) Outstanding(context.Context, string) ([]domain.OutstandingRental, error) {
	return s.outstanding, nil
}
func (s *reportSource) RepairCosts(context.Context, string, string, string) ([]domain.RepairCost, error) {
	return s.repairs, nil
}

func (s *reportSource) get(role, path string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Use(testutil.TestJWTMiddleware())
	httphandler.NewReportHandler(application.NewReportService(s)).Routes(r)
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/reporting/"+path, nil)
	if role != "" {
		testutil.WithAuth(req, uuid.New(), uuid.New(), "x@test.de", role)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func rows[T any](t *testing.T, w *httptest.ResponseRecorder) (data T) {
	t.Helper()
	testutil.AssertStatus(t, w, http.StatusOK)
	envelope := struct {
		Data *T `json:"data"`
	}{&data}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return data
}

const reportYear = "?from=2026-01-01&to=2026-12-31"

func offset(days int) string { return time.Now().AddDate(0, 0, days).Format(time.DateOnly) }

func TestReportRights(t *testing.T) {
	source := &reportSource{}
	for path, want := range map[string]map[string]int{
		"customers" + reportYear: {"": 401, "viewer": 403, "user": 403, "manager": 200, "admin": 200},
		"equipment" + reportYear: {"": 401, "viewer": 403, "user": 403, "manager": 200, "admin": 200},
		"unbilled":               {"": 401, "viewer": 403, "user": 403, "manager": 200, "admin": 200},
		"overdue-returns":        {"": 401, "viewer": 200, "user": 200, "manager": 200, "admin": 200},
		"customers":              {"admin": 400},
		"equipment?from=2026-02-01&to=2026-01-01": {"admin": 400},
		"customers?from=2010-01-01&to=2026-01-01": {"admin": 400},
	} {
		for role, status := range want {
			if got := source.get(role, path).Code; got != status {
				t.Errorf("%s als %q: %d statt %d", path, role, got, status)
			}
		}
	}
	source.projectErr = apperrors.New("SOURCE_UNAVAILABLE", "nicht erreichbar", http.StatusServiceUnavailable)
	for _, path := range []string{"customers" + reportYear, "unbilled", "overdue-returns"} {
		if got := source.get("admin", path).Code; got != http.StatusServiceUnavailable {
			t.Errorf("%s ohne Quelle: %d", path, got)
		}
	}
}

func TestCustomerReportJoinsRevenueAndJobs(t *testing.T) {
	city, club, quiet := uuid.New(), uuid.New(), uuid.New()
	last := domain.Project{ID: uuid.New(), Name: "Sommerfest", Status: "completed", CustomerID: &city, StartDate: "2026-07-10", EndDate: "2026-07-12"}
	source := &reportSource{
		revenue: []domain.CustomerRevenue{{CustomerName: "Laufkundschaft", InvoicedNet: 100}, {CustomerID: &city, CustomerName: "Stadt alt", InvoicedNet: 5000, Received: 1000, Open: 4950}},
		names:   map[uuid.UUID]string{city: "Stadt Musterau", club: "Musikverein", quiet: "Lange her"},
		projects: []domain.Project{
			last,
			{ID: uuid.New(), Status: "archived", CustomerID: &city, StartDate: "2025-12-30", EndDate: "2026-01-02"},
			{ID: uuid.New(), Status: "archived", CustomerID: &city, StartDate: "2025-05-01", EndDate: "2025-05-02"},
			{ID: uuid.New(), Status: "inquiry", CustomerID: &city, StartDate: "2026-08-01"},
			{ID: uuid.New(), Status: "cancelled", CustomerID: &city, StartDate: "2026-08-01"},
			{ID: uuid.New(), Name: "Konzert", Status: "confirmed", CustomerID: &club, StartDate: "2026-06-01"},
			{ID: uuid.New(), Status: "archived", CustomerID: &quiet, StartDate: "2024-06-01"},
			{ID: uuid.New(), Status: "confirmed", StartDate: "2026-06-01"},
		},
	}
	got := rows[[]domain.CustomerReportRow](t, source.get("admin", "customers"+reportYear))
	if len(got) != 3 {
		t.Fatalf("%d Zeilen: %+v", len(got), got)
	}
	if r := got[0]; r.CustomerName != "Stadt Musterau" || r.Jobs != 2 || r.LastJobName != "Sommerfest" || *r.LastJobID != last.ID || r.InvoicedNet != 5000 || r.Received != 1000 || r.Open != 4950 {
		t.Errorf("Stadt: %+v", r)
	}
	if r := got[1]; r.CustomerName != "Laufkundschaft" || r.Jobs != 0 || r.LastJobID != nil {
		t.Errorf("ohne Verknüpfung: %+v", r)
	}
	if r := got[2]; r.CustomerName != "Musikverein" || r.Jobs != 1 || r.InvoicedNet != 0 {
		t.Errorf("ohne Rechnung: %+v", r)
	}
}

func TestEquipmentReportNamesRevenueOnlyWhenLinked(t *testing.T) {
	desk, light := uuid.New(), uuid.New()
	source := &reportSource{
		usage: []domain.EquipmentUsage{{EquipmentID: desk, Name: "Mischpult", RentalPriceDay: 2500, RentalDays: 10, PossibleDays: 30, Projects: 2, Damaged: 1},
			{EquipmentID: light, Name: "Scheinwerfer"}},
		repairs: []domain.RepairCost{{EquipmentID: desk, Repairs: 1, Cost: 4500}},
	}
	got := rows[domain.EquipmentReport](t, source.get("manager", "equipment"+reportYear))
	if r := got.Rows[0]; got.RevenueLinked || r.Revenue != nil || r.RentalValue != 25000 || r.Utilization != 33.3 || r.RepairCost != 4500 || r.Repairs != 1 || r.Damaged != 1 {
		t.Fatalf("ohne Verknüpfung: %+v", r)
	}
	if err := json.Unmarshal([]byte(`{"linked":true,"rows":[{"equipment_id":"`+desk.String()+`","invoiced_net":19900}]}`), &source.equipment); err != nil {
		t.Fatal(err)
	}
	got = rows[domain.EquipmentReport](t, source.get("manager", "equipment"+reportYear))
	if !got.RevenueLinked || *got.Rows[0].Revenue != 19900 || *got.Rows[1].Revenue != 0 {
		t.Fatalf("mit Verknüpfung: %+v", got)
	}
}

func TestUnbilledListsFinishedJobsWithoutInvoice(t *testing.T) {
	customer := uuid.New()
	project := func(name, status, end string) domain.Project {
		return domain.Project{ID: uuid.New(), Name: name, Status: status, CustomerID: &customer, StartDate: end, EndDate: end}
	}
	finished, partly, billed := project("Fertig", "completed", offset(-5)), project("Teilweise", "completed", offset(-9)), project("Berechnet", "completed", offset(-5))
	source := &reportSource{
		names: map[uuid.UUID]string{customer: "Stadt Musterau"},
		projects: []domain.Project{finished, partly, billed, project("Vorbei", "active", offset(-2)), project("Läuft", "active", offset(1)),
			project("Heute", "active", offset(0)), project("Anfrage", "inquiry", offset(-5)), project("Abgesagt", "cancelled", offset(-5)), project("Erledigt", "invoiced", offset(-5))},
		billing: []domain.ProjectBilling{{ProjectID: billed.ID, Billed: true}, {ProjectID: partly.ID, InvoicedNet: 5000, OpenDocuments: 1}},
	}
	got := rows[[]domain.UnbilledProject](t, source.get("admin", "unbilled"))
	if len(got) != 3 || got[0].Name != "Teilweise" || got[0].InvoicedNet != 5000 || got[0].OpenDocuments != 1 || got[1].Name != "Fertig" || got[1].CustomerName != "Stadt Musterau" || got[2].Name != "Vorbei" {
		t.Fatalf("%+v", got)
	}
}

func TestOverdueReturnsFallBackToTheProject(t *testing.T) {
	project := func(name, status, end string) domain.Project {
		return domain.Project{ID: uuid.New(), Name: name, Status: status, StartDate: end, EndDate: end}
	}
	planned, over, running, closed := project("Geplant", "active", offset(3)), project("Vorbei", "active", offset(-4)), project("Läuft", "active", offset(0)), project("Abgesagt", "cancelled", offset(9))
	ends := rental.DayStart(time.Now().In(rental.Berlin)).AddDate(0, 0, -1) // letzter Miettag war vorgestern
	source := &reportSource{projects: []domain.Project{planned, over, running, closed}}
	for _, p := range source.projects {
		source.outstanding = append(source.outstanding, domain.OutstandingRental{EquipmentID: uuid.New(), EquipmentName: "Kabel", ProjectID: p.ID, Quantity: 2})
	}
	source.outstanding[0].EndsAt = &ends
	// Ein Projekt mit Uhrzeit ist ab dieser Uhrzeit überfällig, nicht erst am nächsten Tag.
	minute, soon := time.Now().Add(-time.Minute), time.Now().Add(time.Hour)
	exact, later := project("Uhrzeit", "active", offset(0)), project("Gleich", "active", offset(0))
	exact.OccupiedUntil, later.OccupiedUntil = &minute, &soon
	source.projects = append(source.projects, exact, later)
	for _, p := range source.projects[4:] {
		source.outstanding = append(source.outstanding, domain.OutstandingRental{EquipmentID: uuid.New(), EquipmentName: "Kabel", ProjectID: p.ID, Quantity: 1})
	}
	got := rows[[]domain.OverdueReturn](t, source.get("viewer", "overdue-returns"))
	if len(got) != 4 || got[3].ProjectName != "Uhrzeit" || got[3].DaysOverdue != 0 || !got[3].DueAt.Equal(minute) {
		t.Fatalf("exact end: %+v", got)
	}
	if got[0].ProjectName != "Vorbei" || got[0].DaysOverdue != 4 || got[1].ProjectName != "Geplant" || got[1].DueDate != ends.AddDate(0, 0, -1).Format(time.DateOnly) || !got[1].DueAt.Equal(ends) || got[2].ProjectName != "Abgesagt" || got[2].DaysOverdue != 0 {
		t.Fatalf("%+v", got)
	}
}
