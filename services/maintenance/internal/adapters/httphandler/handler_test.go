package httphandler_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/application"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

type harness struct {
	router    http.Handler
	schedules *mockScheduleRepo
	tasks     *mockTaskRepo
	holds     *mockHoldRepo
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	calendar, err := application.NewCalendar("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	schedules, tasks, logger := &mockScheduleRepo{}, &mockTaskRepo{}, zerolog.Nop()
	holdRepo, remote := &mockHoldRepo{}, &mockRemote{}
	holds := application.NewHoldService(remote, holdRepo, logger)
	noop := func(next http.Handler) http.Handler { return next }
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	router := httphandler.NewRouter(
		httphandler.NewScheduleHandler(application.NewScheduleService(schedules, remote, calendar, logger)),
		httphandler.NewTaskHandler(application.NewTaskService(tasks, schedules, mockLogRepo{}, holds, remote, remote, calendar, logger)),
		httphandler.NewECheckHandler(application.NewECheckService(mockECheckRepo{}, holds, remote, calendar, logger)),
		httphandler.NewDashboardHandler(application.NewDashboardService(mockDashboardRepo{}, holds, calendar)),
		httphandler.NewHoldHandler(holds),
		logger, ok, ok, testutil.TestJWTMiddleware(), noop, noop, noop,
	)
	return &harness{router: router, schedules: schedules, tasks: tasks, holds: holdRepo}
}

func (h *harness) do(method, path string, body any, role string) *httptest.ResponseRecorder {
	request := testutil.NewJSONRequest(method, path, body)
	if role != "" {
		request = testutil.WithAuth(request, uuid.New(), uuid.New(), "test@example.test", role)
	}
	recorder := httptest.NewRecorder()
	h.router.ServeHTTP(recorder, request)
	return recorder
}

const (
	schedulesPath = "/api/v1/maintenance-schedules"
	tasksPath     = "/api/v1/maintenance-tasks"
	echeckPath    = "/api/v1/maintenance/echeck"
	holdsPath     = "/api/v1/maintenance/holds"
	dashboardPath = "/api/v1/maintenance/dashboard"
)

type object map[string]any

func TestRoutes(t *testing.T) {
	id, equipment := "/"+uuid.NewString(), uuid.NewString()
	echeck := object{"equipment_id": equipment, "check_date": "2026-01-05", "performed_by": "Prüfer Test",
		"visual_inspection_ok": true, "functional_test_ok": true, "insulation_resistance": 20, "result": "passed"}
	lenient := object{"equipment_id": equipment, "check_date": "2026-01-05", "performed_by": "Prüfer Test",
		"visual_inspection_ok": false, "functional_test_ok": true, "insulation_resistance": 20, "result": "passed"}

	cases := []struct {
		name, method, path string
		body               any
		role               string
		want               int
	}{
		{"Pläne", "GET", schedulesPath, nil, "crew", 200},
		{"Plan", "GET", schedulesPath + id, nil, "crew", 200},
		{"Plan anlegen", "POST", schedulesPath, object{"name": "Jahr", "equipment_id": equipment, "interval_days": 365}, "manager", 201},
		{"Plan ohne Name", "POST", schedulesPath, object{"equipment_id": equipment}, "admin", 400},
		{"Plan ändern", "PUT", schedulesPath + id, object{"is_active": false}, "manager", 200},
		{"Plan Intervall", "PUT", schedulesPath + id, object{"interval_days": 0}, "manager", 400},
		{"Aufgaben", "GET", tasksPath, nil, "crew", 200},
		{"Aufgabe", "GET", tasksPath + id, nil, "crew", 200},
		{"Verlauf", "GET", tasksPath + id + "/logs", nil, "crew", 200},
		{"Aufgabe anlegen", "POST", tasksPath, object{"title": "Sicherung", "equipment_id": equipment, "priority": "high"}, "admin", 201},
		{"alte Priorität", "POST", tasksPath, object{"title": "Sicherung", "equipment_id": equipment, "priority": "normal"}, "admin", 201},
		{"falsche Priorität", "POST", tasksPath, object{"title": "Sicherung", "equipment_id": equipment, "priority": "sofort"}, "admin", 400},
		{"ohne Titel", "POST", tasksPath, object{"equipment_id": equipment}, "admin", 400},
		{"starten", "PUT", tasksPath + id, object{"status": "in_progress"}, "manager", 200},
		{"falscher Status", "PUT", tasksPath + id, object{"status": "fertig"}, "manager", 400},
		{"Abschluss über Update", "PUT", tasksPath + id, object{"status": "completed"}, "manager", 409},
		{"abschließen", "PATCH", tasksPath + id + "/complete", object{"completion_notes": "ok", "cost": 1250}, "manager", 200},
		{"abschließen ohne Inhalt", "PATCH", tasksPath + id + "/complete", nil, "manager", 200},
		{"löschen", "DELETE", tasksPath + id, nil, "admin", 200},
		{"löschen als Manager", "DELETE", tasksPath + id, nil, "manager", 403},
		{"ungültige Kennung", "GET", tasksPath + "/abc", nil, "admin", 400},
		{"E-Checks", "GET", echeckPath, nil, "crew", 200},
		{"überfällig", "GET", echeckPath + "/overdue", nil, "crew", 200},
		{"Gerätehistorie", "GET", echeckPath + id, nil, "crew", 200},
		{"E-Check", "POST", echeckPath, echeck, "manager", 201},
		{"E-Check zu mild", "POST", echeckPath, lenient, "manager", 400},
		{"Schreiben ohne Recht", "POST", echeckPath, echeck, "crew", 403},
		{"Plan ohne Recht", "PUT", schedulesPath + id, object{"is_active": false}, "crew", 403},
		{"Aufgabe ohne Recht", "PATCH", tasksPath + id + "/complete", nil, "crew", 403},
		{"Sperren", "GET", holdsPath + "?equipment_id=" + equipment, nil, "crew", 200},
		{"Sperren ohne Gerät", "GET", holdsPath, nil, "crew", 400},
		{"unbekannte Sperre", "PUT", holdsPath + id, nil, "manager", 404},
		{"unbekannte Sperre aufheben", "DELETE", holdsPath + id, nil, "manager", 404},
		{"Sperre ohne Vorgang aufheben", "DELETE", holdsPath + id + "?equipment_id=" + equipment, nil, "manager", 204},
		{"sperren ohne Recht", "PUT", holdsPath + id, nil, "crew", 403},
		{"aufheben ohne Recht", "DELETE", holdsPath + id, nil, "crew", 403},
		{"Reparaturkosten", "GET", tasksPath + "/report?from=2026-01-01&to=2026-12-31", nil, "manager", 200},
		{"Reparaturkosten ohne Zeitraum", "GET", tasksPath + "/report", nil, "admin", 400},
		{"Reparaturkosten ohne Recht", "GET", tasksPath + "/report?from=2026-01-01&to=2026-12-31", nil, "crew", 403},
		{"ohne Anmeldung", "GET", dashboardPath, nil, "", 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			testutil.AssertStatus(t, newHarness(t).do(c.method, c.path, c.body, c.role), c.want)
		})
	}
}

func TestDashboardAndLimits(t *testing.T) {
	h := newHarness(t)
	testutil.AssertBodyContains(t, h.do("GET", dashboardPath, nil, "crew"), `"tests_this_month":4`)
	limits := h.do("GET", echeckPath+"/limits", nil, "crew")
	testutil.AssertBodyContains(t, limits, `"protection_conductor_max_ohm":0.3`)
	testutil.AssertBodyContains(t, limits, `"leakage_current_max_ma":3.5`)
}

func TestHoldSetAndRelease(t *testing.T) {
	h, reference := newHarness(t), uuid.New()
	h.holds.lock = domain.EquipmentLock{EquipmentID: uuid.New(), ReferenceID: reference, Reason: domain.LockOpenRepair, Needed: true}
	path := holdsPath + "/" + reference.String()
	testutil.AssertStatus(t, h.do("PUT", path, object{"quantity": 5}, "manager"), 400)
	set := h.do("PUT", path, object{"quantity": 2}, "manager")
	testutil.AssertStatus(t, set, 200)
	testutil.AssertBodyContains(t, set, `"active":true,"quantity":2`)
	testutil.AssertStatus(t, h.do("DELETE", path, nil, "admin"), 409)
	h.holds.lock.Needed = false
	testutil.AssertStatus(t, h.do("PUT", path, nil, "manager"), 409)
	testutil.AssertStatus(t, h.do("DELETE", path, nil, "manager"), 204)
	if h.holds.lock.Active {
		t.Error("Sperre noch aktiv")
	}
}

func TestTaskFilters(t *testing.T) {
	h, equipment := newHarness(t), uuid.New()
	query := "?state=open&task_type=repair&page=2&per_page=5&equipment_id=" + equipment.String()
	testutil.AssertStatus(t, h.do("GET", tasksPath+query, nil, "crew"), 200)
	f := h.tasks.filter
	if f.State != "open" || f.TaskType != "repair" || f.Page != 2 || f.PerPage != 5 || *f.EquipmentID != equipment {
		t.Errorf("Filter %+v", f)
	}
	for _, bad := range []string{"?status=x", "?state=x", "?task_type=x", "?equipment_id=x", "?schedule_id=x"} {
		testutil.AssertStatus(t, h.do("GET", tasksPath+bad, nil, "crew"), 400)
	}
	testutil.AssertStatus(t, h.do("GET", schedulesPath+"?is_active=x", nil, "crew"), 400)
	testutil.AssertStatus(t, h.do("GET", schedulesPath+"?is_active=true", nil, "crew"), 200)
	if h.schedules.filter.Active == nil || !*h.schedules.filter.Active {
		t.Error("is_active nicht übernommen")
	}
}

func TestErrorsReachClientWithoutInternals(t *testing.T) {
	h := newHarness(t)
	h.tasks.err = domain.ErrTaskNotFound
	missing := h.do("GET", tasksPath+"/"+uuid.NewString(), nil, "crew")
	testutil.AssertStatus(t, missing, 404)
	testutil.AssertBodyContains(t, missing, "Aufgabe nicht gefunden")

	h.tasks.err = errors.New(`pq: relation "geheim" fehlt`)
	broken := h.do("GET", tasksPath, nil, "crew")
	testutil.AssertStatus(t, broken, 500)
	if strings.Contains(broken.Body.String(), "geheim") {
		t.Errorf("interner Fehler sichtbar: %s", broken.Body)
	}
}
