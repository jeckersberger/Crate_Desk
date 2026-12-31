package httphandler_test

import (
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// Ein Einsatz mit genauer Zeit belegt die Person minutengenau.
func TestAssignmentTimesPostgres(t *testing.T) {
	api := newCrewAPI(t)
	kim, other := api.member("Kim"), api.member("Andere")
	// Freitag 14:00 bis Samstag 02:00 in Berlin.
	job := func(from, until string) object {
		return object{"project_id": testProject, "role": "Lichttechniker", "starts_at": from, "ends_at": until, "place": "Halle 1"}
	}
	evening := job("2026-08-07T14:00:00+02:00", "2026-08-08T02:00:00+02:00")
	evening["id"] = uuid.NewString()
	first := api.must(201, "POST", kim+"/assignments", evening).(object)
	if first["start_date"] != "2026-08-07" || first["end_date"] != "2026-08-08" || first["place"] != "Halle 1" || first["starts_at"] != "2026-08-07T12:00:00Z" {
		t.Fatalf("first: %v", first)
	}
	if again := api.must(201, "POST", kim+"/assignments", evening).(object); again["id"] != first["id"] {
		t.Fatalf("repeated: %v", again)
	}
	api.must(409, "POST", other+"/assignments", evening) // dieselbe ID für jemand anderen

	api.must(409, "POST", kim+"/assignments", job("2026-08-08T01:59:00+02:00", "2026-08-08T04:00:00+02:00"))
	next := api.must(201, "POST", kim+"/assignments", job("2026-08-08T02:00:00+02:00", "2026-08-08T04:00:00+02:00")).(object)
	api.must(400, "POST", kim+"/assignments", job("2026-08-09T04:00:00+02:00", "2026-08-09T04:00:00+02:00"))
	api.must(400, "POST", kim+"/assignments", object{"project_id": testProject, "starts_at": "2026-08-09T04:00:00+02:00"})

	// Tagesweise Einsätze und Abwesenheiten zählen den ganzen Tag.
	api.must(201, "POST", other+"/assignments", object{"project_id": testProject, "start_date": "2026-08-10", "end_date": "2026-08-10"})
	api.must(409, "POST", other+"/assignments", job("2026-08-10T23:00:00+02:00", "2026-08-11T01:00:00+02:00"))
	api.must(201, "POST", other+"/assignments", job("2026-08-11T00:00:00+02:00", "2026-08-11T01:00:00+02:00"))

	// Ein zweiter Einsatz am selben Tag braucht eine Bestätigung.
	day := object{"project_id": testProject, "start_date": "2026-08-09", "end_date": "2026-08-11"}
	if code, _, message := api.call("POST", other+"/assignments", day); code != 409 || message != domain.ErrMemberBusyDay.Message {
		t.Fatalf("refused: %d %s", code, message)
	}
	api.must(409, "POST", other+"/assignments", object{"project_id": testProject, "end_date": "2026-08-10"})
	day["allow_overlap"] = true
	second := api.must(201, "POST", other+"/assignments", day).(object)
	api.must(200, "PUT", other+"/assignments/"+second["id"].(string)+"/status", object{"status": "cancelled"})
	// Genaue Zeiten überschneiden sich auch mit Bestätigung nie.
	exact := job("2026-08-11T00:30:00+02:00", "2026-08-11T02:00:00+02:00")
	exact["allow_overlap"] = true
	api.must(409, "POST", other+"/assignments", exact)
	api.must(201, "POST", "/availability/blocks", object{"crew_member_id": other[1:], "block_type": "vacation", "start_date": "2026-08-07", "end_date": "2026-08-07"})

	free := func(query string) map[string]any {
		t.Helper()
		state := map[string]any{}
		for _, row := range api.must(200, "GET", "/free?"+query, nil).([]any) {
			state[row.(object)["id"].(string)] = row.(object)["busy"]
		}
		return state
	}
	night := "from=2026-08-07T20:00:00%2B02:00&until=2026-08-07T21:00:00%2B02:00"
	if got := free(night); got[kim[1:]] != "assigned" || got[other[1:]] != "absent" {
		t.Fatalf("busy: %v", got)
	}
	if got := free(night + "&except_project=" + testProject.String()); got[kim[1:]] != "" {
		t.Fatalf("own project counts: %v", got)
	}
	api.must(400, "GET", "/free?from=morgen", nil)
	api.as("user").must(403, "GET", "/free?"+night, nil)

	// Verlegen prüft genauso und verlangt eine neue Zusage.
	path := kim + "/assignments/" + next["id"].(string)
	api.must(200, "PUT", path+"/status", object{"status": "confirmed"})
	api.must(409, "PUT", path+"/times", object{"starts_at": "2026-08-08T01:00:00+02:00", "ends_at": "2026-08-08T04:00:00+02:00", "place": "Halle 2"})
	if moved := api.must(200, "PUT", path+"/times", object{"starts_at": "2026-08-08T03:00:00+02:00", "ends_at": "2026-08-08T05:00:00+02:00", "place": "Halle 2"}).(object); moved["status"] != "planned" || moved["place"] != "Halle 2" {
		t.Fatalf("moved: %v", moved)
	}
	api.must(404, "PUT", other+"/assignments/"+next["id"].(string)+"/times", object{"starts_at": "2026-08-08T03:00:00+02:00", "ends_at": "2026-08-08T05:00:00+02:00", "place": ""})

	// Eine Absage gibt die Zeit frei; neu planen geht nur, solange sie frei ist.
	api.must(200, "PUT", path+"/status", object{"status": "cancelled"})
	api.must(201, "POST", kim+"/assignments", job("2026-08-08T03:00:00+02:00", "2026-08-08T04:00:00+02:00"))
	api.must(409, "PUT", path+"/status", object{"status": "planned"})
}

// Zwei gleichzeitige Zusagen dürfen dieselbe Person nicht doppelt vergeben.
func TestAssignmentTimesConcurrentPostgres(t *testing.T) {
	api := newCrewAPI(t)
	kim := api.member("Kim")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			api.call("POST", kim+"/assignments", object{"project_id": testProject, "starts_at": "2026-08-07T14:00:00+02:00", "ends_at": "2026-08-07T15:00:00+02:00"})
		})
	}
	wg.Wait()
	if rows := api.must(200, "GET", "-assignments", nil).([]any); len(rows) != 1 {
		t.Fatalf("booked %d times", len(rows))
	}
}
