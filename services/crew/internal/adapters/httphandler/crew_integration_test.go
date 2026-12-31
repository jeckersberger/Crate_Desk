package httphandler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/infrastructure/postgres"
)

var testProject = uuid.MustParse("5b0c1d9a-8f0e-4b53-9a59-3f4f8a1f7c11")

// newCrewAPI wires the real services to an isolated, freshly migrated schema.
func newCrewAPI(t *testing.T) accountAPI {
	pool, log, projects := accountPool(t), zerolog.Nop(), knownProjects{testProject: "Messe; Halle 1"}
	members, assignments := postgres.NewCrewMemberRepo(pool), postgres.NewAssignmentRepo(pool)
	planning := application.NewAssignmentService(assignments, members, log)
	planning.Announce(projects, func() {})
	noop := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	router := httphandler.NewRouter(httphandler.NewCrewHandler(application.NewCrewService(members, log), log),
		httphandler.NewAssignmentHandler(planning, log),
		httphandler.NewQualificationHandler(application.NewQualificationService(postgres.NewQualificationRepo(pool), members, log), log),
		httphandler.NewTimeTrackingHandler(application.NewTimeTrackingService(postgres.NewTimeEntryRepo(pool), members, assignments, projects, log), log),
		httphandler.NewAvailabilityHandler(application.NewAvailabilityService(postgres.NewAvailabilityRepo(pool), members, log), log),
		httphandler.NewAvailabilityBlockHandler(application.NewAvailabilityBlockService(postgres.NewAvailabilityBlockRepo(pool), members, log), log),
		httphandler.NewSkillMatchHandler(nil, log), httphandler.NewBookingRequestHandler(application.NewBookingRequestService(postgres.NewBookingRequestRepo(pool), assignments, members, log), log), httphandler.NewAccountHandler(nil),
		health, health, testutil.TestJWTMiddleware(), noop, noop, noop)
	return accountAPI{t: t, router: router, pool: pool, tenantID: uuid.New(), userID: uuid.New(), role: "manager"}
}

func (a accountAPI) as(role string) accountAPI { a.role = role; return a }

func TestCrewMemberLifecyclePostgres(t *testing.T) {
	api := newCrewAPI(t)
	member := api.member("Kim")
	updated := api.must(200, "PUT", member, object{"hourly_rate": 3550, "notes": "intern", "skills": []string{"Ton"}}).(object)
	if updated["hourly_rate"] != 3550.0 || updated["last_name"] != "Test" {
		t.Fatalf("partial update: %v", updated)
	}
	api.must(400, "PUT", member, object{"first_name": strings.Repeat("a", 256)})
	api.must(400, "PUT", member, object{"hourly_rate": 1 << 40})
	if skills := api.must(200, "PUT", member, object{"skills": []string{}}).(object)["skills"].([]any); len(skills) != 0 {
		t.Fatalf("skills not cleared: %v", skills)
	}

	// Lohn und interne Notizen sieht nur die Verwaltung.
	for _, path := range []string{member, "/"} {
		seen := api.as("user").must(200, "GET", path, nil)
		if list, ok := seen.([]any); ok {
			seen = list[0]
		}
		if row := seen.(object); row["hourly_rate"] != 0.0 || row["notes"] != nil || row["first_name"] != "Kim" {
			t.Fatalf("personnel data visible: %v", row)
		}
	}
	api.as("user").must(403, "PUT", member, object{"notes": "x"})
	stranger := api
	stranger.tenantID = uuid.New()
	stranger.must(404, "GET", member, nil)
	stranger.must(404, "PUT", member, object{"notes": "x"})
	stranger.as("admin").must(404, "DELETE", member, nil)

	// Mit Einsatz oder Arbeitszeit nur stilllegen, stillgelegt nicht mehr einplanen.
	assignment := api.must(201, "POST", member+"/assignments", object{"project_id": uuid.NewString()}).(object)["id"].(string)
	api.as("admin").must(409, "DELETE", member, nil)
	path := member + "/assignments/" + assignment + "/status"
	api.must(409, "PUT", path, object{"status": "completed"})
	api.as("user").must(403, "PUT", path, object{"status": "confirmed"})
	stranger.must(404, "PUT", path, object{"status": "confirmed"})
	api.must(404, "PUT", api.member("Andere")+"/assignments/"+assignment+"/status", object{"status": "confirmed"})
	for _, status := range []string{"confirmed", "active", "completed"} {
		if got := api.must(200, "PUT", path, object{"status": status}).(object)["status"]; got != status {
			t.Fatalf("status %v", got)
		}
	}
	api.must(200, "PUT", member, object{"is_active": false})
	api.must(409, "POST", member+"/assignments", object{"project_id": uuid.NewString()})
	api.must(409, "POST", "/time-tracking/check-in", object{"crew_member_id": member[1:]})
	api.as("admin").must(204, "DELETE", api.member("Unbenutzt"), nil)
}

func TestQualificationsPostgres(t *testing.T) {
	api := newCrewAPI(t)
	member := api.member("Kim")
	api.must(400, "POST", member+"/qualifications", object{"name": "Stapler", "expires_at": "morgen"})
	created := api.must(201, "POST", member+"/qualifications", object{"name": " Staplerschein ", "issued_at": "2026-01-01", "expires_at": "2030-01-01", "certificate_number": "S-1"}).(object)
	if created["name"] != "Staplerschein" || created["expires_at"] != "2030-01-01" {
		t.Fatalf("created: %v", created)
	}
	path := member + "/qualifications/" + created["id"].(string)
	stranger := api
	stranger.tenantID = uuid.New()
	stranger.must(404, "POST", member+"/qualifications", object{"name": "x"})
	stranger.must(404, "DELETE", path, nil)
	api.as("user").must(403, "DELETE", path, nil)
	api.must(204, "DELETE", path, nil)
	api.must(404, "DELETE", path, nil)
}

func TestAbsencesPostgres(t *testing.T) {
	api := newCrewAPI(t)
	member := api.member("Kim")
	const base = "/availability/blocks"
	sick := object{"crew_member_id": member[1:], "block_type": "sick", "start_date": "2026-11-02", "end_date": "2026-11-04", "notes": "Attest"}
	block := api.must(201, "POST", base, sick).(object)
	api.must(409, "POST", base, sick)
	api.must(400, "POST", base, object{"crew_member_id": member[1:], "block_type": "partial", "start_date": "2026-12-02", "end_date": "2026-12-04"})
	query := base + "?start=2026-11-01&end=2026-11-30"
	if row := api.must(200, "GET", query, nil).([]any)[0].(object); row["block_type"] != "sick" || row["notes"] != "Attest" {
		t.Fatalf("manager view: %v", row)
	}
	if row := api.as("user").must(200, "GET", query, nil).([]any)[0].(object); row["block_type"] != "blocked" || row["notes"] != nil {
		t.Fatalf("illness visible to everyone: %v", row)
	}
	stranger := api
	stranger.tenantID = uuid.New()
	stranger.must(404, "DELETE", base+"/"+block["id"].(string), nil)
	api.must(204, "DELETE", base+"/"+block["id"].(string), nil)
}
