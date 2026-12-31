package httphandler_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestOwnAssignmentsPostgres(t *testing.T) {
	api := newCrewAPI(t)
	member, other := api.member("Kim"), api.member("Andere")
	plan := func(who string) string {
		return api.must(201, "POST", who+"/assignments", object{"project_id": testProject, "start_date": "2026-08-01", "end_date": "2026-08-03", "allow_overlap": true}).(object)["id"].(string)
	}
	mine, second, foreign := plan(member), plan(member), plan(other)
	user := api.as("user")
	if me := user.must(200, "GET", "/me", nil); me != nil {
		t.Fatalf("not linked: %v", me)
	}
	user.must(403, "GET", "/me/assignments", nil)
	api.link(member)
	if me := user.must(200, "GET", "/me", nil).(object); me["id"] != member[1:] {
		t.Fatalf("me: %v", me)
	}
	if rows := user.must(200, "GET", "/me/assignments", nil).([]any); len(rows) != 2 {
		t.Fatalf("own assignments: %v", rows)
	}

	booking := func(assignment string) object {
		return api.must(201, "POST", "-booking-requests", object{"assignment_id": assignment, "project_name": "Messe"}).(object)
	}
	status := func(id any) any {
		t.Helper()
		for _, row := range api.must(200, "GET", "-booking-requests", nil).([]any) {
			if row.(object)["id"] == id {
				return row.(object)["status"]
			}
		}
		t.Fatalf("request %v missing", id)
		return nil
	}
	answer := func(id string) string { return "/me/assignments/" + id + "/response" }

	request := booking(mine)
	user.must(400, "POST", answer(mine), object{"status": "vielleicht"})
	user.must(403, "POST", answer(foreign), object{"status": "accepted"})
	user.must(404, "POST", answer(uuid.NewString()), object{"status": "accepted"})
	api.as("viewer").must(403, "POST", answer(mine), object{"status": "accepted"})
	if a := user.must(200, "POST", answer(mine), object{"status": "accepted", "message": "Bin dabei"}).(object); a["status"] != "confirmed" || a["response_message"] != "Bin dabei" || a["responded_by"] != api.userID.String() {
		t.Fatalf("accepted: %v", a)
	}
	user.must(409, "POST", answer(mine), object{"status": "declined"})
	if got := status(request["id"]); got != "accepted" {
		t.Fatalf("booking request %v", got)
	}

	// Sagt die Disposition ab, gilt der verschickte Link nicht mehr.
	request = booking(second)
	path := member + "/assignments/" + second + "/status"
	api.must(200, "PUT", path, object{"status": "cancelled"})
	if got := status(request["id"]); got != "withdrawn" {
		t.Fatalf("withdrawn: %v", got)
	}
	api.must(409, "POST", "-booking-requests/"+request["response_token"].(string)+"/respond", object{"status": "accepted"})
	user.must(409, "POST", answer(second), object{"status": "accepted"})

	// Neu planen, Anfrage ablaufen lassen, erneut anfragen.
	api.must(200, "PUT", path, object{"status": "planned"})
	expired := booking(second)
	api.must(409, "POST", "-booking-requests", object{"assignment_id": second, "project_name": "Messe"})
	if _, err := api.pool.Exec(context.Background(), "UPDATE crew_booking_requests SET created_at = NOW() - interval '31 days', expires_at = NOW() - interval '1 day' WHERE id = $1", expired["id"]); err != nil {
		t.Fatal(err)
	}
	details := "-booking-requests/" + expired["response_token"].(string) + "/details"
	api.must(410, "GET", details, nil)
	if got := status(expired["id"]); got != "expired" {
		t.Fatalf("expired: %v", got)
	}
	booking(second)
	api.must(410, "GET", details, nil)
	api.must(410, "POST", "-booking-requests/"+expired["response_token"].(string)+"/respond", object{"status": "accepted"})

	for query, want := range map[string]int{
		"": 3, "?crew_member_id=" + member[1:]: 2, "?from=2026-08-03&to=2026-08-10": 3, "?from=2026-08-04": 0, "?to=2026-07-31": 0, "?project_id=" + uuid.NewString(): 0,
	} {
		if rows := api.must(200, "GET", "-assignments"+query, nil).([]any); len(rows) != want {
			t.Errorf("%q: %d assignments, want %d", query, len(rows), want)
		}
	}
	api.must(400, "GET", "-assignments?from=morgen", nil)
	api.must(400, "GET", "/availability/blocks?start=morgen", nil)
}
