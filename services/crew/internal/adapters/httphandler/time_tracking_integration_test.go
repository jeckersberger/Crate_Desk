package httphandler_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

const timeBase = "/time-tracking"

func (a accountAPI) link(member string) {
	a.t.Helper()
	if _, err := a.pool.Exec(context.Background(), "UPDATE crew_members SET user_id = $1 WHERE id = $2", a.userID, member[1:]); err != nil {
		a.t.Fatal(err)
	}
}

func (a accountAPI) shiftTimer(id any, by string) {
	a.t.Helper()
	if _, err := a.pool.Exec(context.Background(), "UPDATE time_entries SET check_in_time = check_in_time - $1::interval, break_started_at = break_started_at - $1::interval WHERE id = $2", by, id); err != nil {
		a.t.Fatal(err)
	}
}

func TestTimerPostgres(t *testing.T) {
	api := newCrewAPI(t)
	member, other := api.member("Kim"), api.member("Andere")
	start := object{"crew_member_id": member[1:], "project_id": testProject, "activity": "Aufbau"}

	// Gleichzeitige Starts: genau einer gewinnt.
	var wg sync.WaitGroup
	codes := make(chan int, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _, _ := api.call("POST", timeBase+"/check-in", start)
			codes <- code
		}()
	}
	wg.Wait()
	close(codes)
	count := map[int]int{}
	for code := range codes {
		count[code]++
	}
	if count[201] != 1 || count[409] != 5 {
		t.Fatalf("parallel starts: %v", count)
	}
	running := api.must(200, "GET", timeBase+"/active/"+member[1:], nil).(object)
	if running["activity"] != "Aufbau" || running["crew_member_name"] != "Kim Test" || running["project_id"] != testProject.String() {
		t.Fatalf("running: %v", running)
	}
	if none := api.must(200, "GET", timeBase+"/active/"+other[1:], nil); none != nil {
		t.Fatalf("no timer must be null: %v", none)
	}

	who := object{"crew_member_id": member[1:]}
	api.must(409, "POST", timeBase+"/break-end", who)
	api.must(200, "POST", timeBase+"/break-start", who)
	api.must(409, "POST", timeBase+"/break-start", who)
	api.shiftTimer(running["id"], "2 hours")
	if e := api.must(200, "POST", timeBase+"/break-end", who).(object); e["break_minutes"] != 120.0 {
		t.Fatalf("break: %v", e)
	}
	api.shiftTimer(running["id"], "1 hour")
	stopped := api.must(200, "POST", timeBase+"/check-out", object{"crew_member_id": member[1:], "notes": "fertig"}).(object)
	if stopped["duration_minutes"] != 60.0 || stopped["break_minutes"] != 120.0 || stopped["status"] != "completed" || stopped["notes"] != "fertig" {
		t.Fatalf("stopped: %v", stopped)
	}
	api.must(409, "POST", timeBase+"/check-out", who)

	// Ein vergessener Timer lässt sich nur mit dem tatsächlichen Ende beenden.
	forgotten := api.must(201, "POST", timeBase+"/check-in", object{"crew_member_id": other[1:]}).(object)
	api.shiftTimer(forgotten["id"], "50 hours")
	api.must(400, "POST", timeBase+"/check-out", object{"crew_member_id": other[1:]})
	end := time.Now().Add(-42 * time.Hour).Format(time.RFC3339)
	if e := api.must(200, "POST", timeBase+"/check-out", object{"crew_member_id": other[1:], "check_out_time": end, "break_minutes": 30}).(object); e["duration_minutes"].(float64) < 448 || e["duration_minutes"].(float64) > 450 {
		t.Fatalf("forgotten: %v", e)
	}

	events := api.must(200, "GET", timeBase+"/entries/"+running["id"].(string)+"/events", nil).([]any)
	var actions []string
	for _, e := range events {
		actions = append(actions, e.(object)["action"].(string))
	}
	if strings.Join(actions, ",") != "stopped,break_ended,break_started,started" {
		t.Fatalf("log: %v", actions)
	}

	api.must(400, "POST", timeBase+"/check-in", object{"crew_member_id": member[1:], "project_id": uuid.New()})
	api.must(400, "POST", timeBase+"/check-in", object{"crew_member_id": member[1:], "projekt": 1})
	foreign := api.must(201, "POST", other+"/assignments", object{"project_id": testProject}).(object)["id"]
	api.must(400, "POST", timeBase+"/check-in", object{"crew_member_id": member[1:], "assignment_id": foreign})
	own := api.must(201, "POST", member+"/assignments", object{"project_id": testProject}).(object)["id"]
	if e := api.must(201, "POST", timeBase+"/check-in", object{"crew_member_id": member[1:], "assignment_id": own}).(object); e["project_id"] != testProject.String() {
		t.Fatalf("project of the assignment: %v", e)
	}
}

func TestTimeEntriesPostgres(t *testing.T) {
	api := newCrewAPI(t)
	member, other := api.member("Kim"), api.member("Andere")
	manual := func(from, to string) object {
		return object{"crew_member_id": member[1:], "project_id": testProject, "activity": "Abbau", "check_in_time": from, "check_out_time": to, "break_minutes": 30, "notes": "=1+1"}
	}
	// 00:30 Uhr in Berlin ist 22:30 Uhr UTC am Vortag.
	entry := api.must(201, "POST", timeBase+"/entries", manual("2026-07-01T00:30:00+02:00", "2026-07-01T06:30:00+02:00")).(object)
	if entry["duration_minutes"] != 330.0 {
		t.Fatalf("duration: %v", entry)
	}
	api.must(409, "POST", timeBase+"/entries", manual("2026-07-01T06:00:00+02:00", "2026-07-01T07:00:00+02:00"))
	next := api.must(201, "POST", timeBase+"/entries", manual("2026-07-01T06:30:00+02:00", "2026-07-01T07:30:00+02:00")).(object)
	api.must(400, "POST", timeBase+"/entries", manual("2026-07-05T06:30:00+02:00", "2026-07-07T07:30:00+02:00"))
	api.must(400, "POST", timeBase+"/entries", manual(time.Now().Add(time.Hour).Format(time.RFC3339), time.Now().Add(2*time.Hour).Format(time.RFC3339)))

	rows := func(query string) int { return len(api.must(200, "GET", timeBase+"/entries?"+query, nil).([]any)) }
	for query, want := range map[string]int{
		"from=2026-07-01&to=2026-07-01":                                   2,
		"from=2026-06-30&to=2026-06-30":                                   0,
		"from=2026-07-01T00:00:00%2B02:00&to=2026-07-01T06:30:00%2B02:00": 1,
		"project_id=" + testProject.String():                              2,
		"project_id=" + uuid.NewString():                                  0,
		"member_id=" + other[1:] + "&from=2026-07-01&to=2026-07-01":       0,
		"member_id=" + member[1:] + "&project_id=" + testProject.String(): 2,
		"": 0,
	} {
		if got := rows(query); got != want {
			t.Errorf("%q: %d rows, want %d", query, got, want)
		}
	}
	for _, query := range []string{"from=gestern", "from=2026-07-02&to=2026-07-01", "member_id=x", "project_id=x"} {
		api.must(400, "GET", timeBase+"/entries?"+query, nil)
	}

	// Korrektur nur mit Grund; alte und neue Werte stehen im Verlauf.
	path := timeBase + "/entries/" + entry["id"].(string)
	fix := manual("2026-07-01T00:00:00+02:00", "2026-07-01T06:00:00+02:00")
	delete(fix, "crew_member_id")
	api.must(400, "PUT", path, fix)
	fix["reason"] = "Beginn falsch notiert"
	if fixed := api.must(200, "PUT", path, fix).(object); fixed["duration_minutes"] != 330.0 || fixed["check_out_time"] == entry["check_out_time"] {
		t.Fatalf("corrected: %v", fixed)
	}
	fix["check_out_time"] = "2026-07-01T06:45:00+02:00"
	api.must(409, "PUT", path, fix)
	log := api.must(200, "GET", path+"/events", nil).([]any)
	latest := log[0].(object)
	if len(log) != 2 || latest["reason"] != "Beginn falsch notiert" || latest["actor_email"] != "admin@example.test" ||
		!strings.HasPrefix(latest["old"].(object)["check_in_time"].(string), "2026-06-30T22:30") && !strings.HasPrefix(latest["old"].(object)["check_in_time"].(string), "2026-07-01T00:30") {
		t.Fatalf("log: %v", log)
	}
	for _, sql := range []string{"UPDATE time_entry_events SET reason = 'x'", "DELETE FROM time_entry_events"} {
		if _, err := api.pool.Exec(context.Background(), sql); err == nil {
			t.Fatalf("log is mutable: %s", sql)
		}
	}

	summary := func() object {
		return api.must(200, "GET", timeBase+"/summary?from=2026-07-01&to=2026-07-31", nil).(object)
	}
	if s := summary(); s["minutes"] != 360.0 || s["entries"] != 2.0 || s["by_member"].([]any)[0].(object)["name"] != "Kim Test" || s["by_project"].([]any)[0].(object)["id"] != testProject.String() {
		t.Fatalf("summary: %v", s)
	}
	cancel := timeBase + "/entries/" + next["id"].(string) + "/cancel"
	api.must(400, "POST", cancel, object{"reason": " "})
	api.must(200, "POST", cancel, object{"reason": "doppelt"})
	api.must(409, "POST", cancel, object{"reason": "doppelt"})
	if s := summary(); s["minutes"] != 330.0 {
		t.Fatalf("cancelled entry still counts: %v", s)
	}
	fix["check_out_time"] = "2026-07-01T06:45:00+02:00"
	api.must(200, "PUT", path, fix) // der stornierte Eintrag blockiert nicht mehr

	export := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		api.router.ServeHTTP(w, testutil.WithAuth(testutil.NewJSONRequest("GET", "/api/v1/crew"+timeBase+"/export?"+query, nil), api.userID, api.tenantID, "a@example.test", "manager"))
		return w
	}
	want := "\ufeffPerson;Beginn;Ende;Pause (Minuten);Arbeitszeit (Minuten);Arbeitszeit (Stunden);Projekt;Tätigkeit;Notiz\r\n" +
		"Kim Test;01.07.2026 00:00;01.07.2026 06:45;30;375;6,25;\"Messe; Halle 1\";Abbau;'=1+1\r\n"
	if w := export("from=2026-07-01&to=2026-07-01"); w.Code != 200 || w.Body.String() != want || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("export %d: %q", w.Code, w.Body)
	}

	api.as("admin").must(409, "DELETE", member, nil)
	stranger := api
	stranger.tenantID = uuid.New()
	stranger.must(404, "PUT", path, fix)
	stranger.must(404, "GET", path+"/events", nil)
	stranger.must(404, "POST", cancel, object{"reason": "x"})
	stranger.must(404, "GET", timeBase+"/active/"+member[1:], nil)
	if got := stranger.must(200, "GET", timeBase+"/entries?from=2026-07-01&to=2026-07-31", nil).([]any); len(got) != 0 {
		t.Fatalf("other tenant: %v", got)
	}
}

func TestOwnTimePostgres(t *testing.T) {
	api := newCrewAPI(t)
	member, other := api.member("Kim"), api.member("Andere")
	day := object{"check_in_time": "2026-07-01T08:00:00+02:00", "check_out_time": "2026-07-01T10:00:00+02:00"}
	foreign := object{"crew_member_id": other[1:]}
	for key, value := range day {
		foreign[key] = value
	}
	foreignID := api.must(201, "POST", timeBase+"/entries", foreign).(object)["id"].(string)

	user := api.as("user")
	if code, _, message := user.call("POST", timeBase+"/check-in", object{}); code != 403 || !strings.Contains(message, "keinem Crew-Mitglied") {
		t.Fatalf("not linked: %d %s", code, message)
	}
	api.link(member)
	user.must(201, "POST", timeBase+"/check-in", object{})
	user.must(200, "GET", timeBase+"/active/"+member[1:], nil)
	user.must(200, "POST", timeBase+"/check-out", object{})
	mine := user.must(201, "POST", timeBase+"/entries", day).(object)
	if mine["crew_member_id"] != member[1:] {
		t.Fatalf("own entry: %v", mine)
	}
	correction := object{"check_in_time": "2026-07-01T08:15:00+02:00", "check_out_time": "2026-07-01T10:00:00+02:00", "reason": "später begonnen"}
	user.must(200, "PUT", timeBase+"/entries/"+mine["id"].(string), correction)
	user.must(403, "POST", timeBase+"/entries/"+mine["id"].(string)+"/cancel", object{"reason": "x"})

	// Fremde Zeiten bleiben verborgen und unveränderlich.
	user.must(403, "GET", timeBase+"/active/"+other[1:], nil)
	user.must(403, "GET", timeBase+"/entries?member_id="+other[1:], nil)
	user.must(403, "POST", timeBase+"/check-in", object{"crew_member_id": other[1:]})
	user.must(403, "POST", timeBase+"/check-out", object{"crew_member_id": other[1:]})
	user.must(403, "POST", timeBase+"/entries", foreign)
	user.must(403, "PUT", timeBase+"/entries/"+foreignID, correction)
	user.must(403, "GET", timeBase+"/entries/"+foreignID+"/events", nil)
	if rows := user.must(200, "GET", timeBase+"/entries?from=2026-07-01&to=2026-07-01", nil).([]any); len(rows) != 1 || rows[0].(object)["id"] != mine["id"] {
		t.Fatalf("own list: %v", rows)
	}
	if s := user.must(200, "GET", timeBase+"/summary?from=2026-07-01&to=2026-07-01", nil).(object); s["minutes"] != 105.0 {
		t.Fatalf("own summary: %v", s)
	}
	viewer := api.as("viewer")
	viewer.must(200, "GET", timeBase+"/entries", nil)
	viewer.must(403, "POST", timeBase+"/check-in", object{})
}
