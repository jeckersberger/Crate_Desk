package httphandler_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/infrastructure/postgres"
)

type inbox struct {
	messages map[uuid.UUID]notify.Message
	order    []notify.Message
	down     bool
}

func (i *inbox) Send(_ context.Context, m notify.Message) error {
	if i.down {
		return errors.New("Benachrichtigungsdienst nicht erreichbar")
	}
	if _, known := i.messages[m.ID]; !known {
		i.order = append(i.order, m)
	}
	i.messages[m.ID] = m
	return nil
}

func TestAssignedPersonIsToldPostgres(t *testing.T) {
	ctx, api := context.Background(), newCrewAPI(t)
	box := &inbox{messages: map[uuid.UUID]notify.Message{}}
	notices := application.NewNotices(postgres.NewNoticeRepo(api.pool), box)
	linked, stranger := api.member("Kim"), api.member("Ohne Konto")
	api.link(linked)
	plan := func(who, start string, more object) string {
		t.Helper()
		body := object{"project_id": testProject, "role": "Ton", "start_date": start, "end_date": "2999-08-03", "allow_overlap": true}
		for key, value := range more {
			body[key] = value
		}
		return api.must(201, "POST", who+"/assignments", body).(object)["id"].(string)
	}
	status := func(id, target string) {
		t.Helper()
		api.must(200, "PUT", linked+"/assignments/"+id+"/status", object{"status": target})
	}
	deliver := func(want ...string) {
		t.Helper()
		box.order = nil
		if err := notices.Assignments(ctx); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range box.order {
			if m.TenantID != api.tenantID || m.UserID == nil || *m.UserID != api.userID || m.Type != "crew_assignment" || m.ReferenceType != "crew_assignment" {
				t.Fatalf("falscher Empfänger: %+v", m)
			}
			got = append(got, m.Title)
		}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("Hinweise %q, erwartet %q", got, want)
		}
	}

	// Ohne Benutzerkonto, vergangen oder gleich wieder abgesagt: kein Hinweis.
	plan(stranger, "2999-08-01", nil)
	plan(linked, "2020-08-01", object{"end_date": "2020-08-03"})
	status(plan(linked, "2999-08-01", nil), "cancelled")
	deliver()

	// Ist der Dienst weg, bleibt der Hinweis vorgemerkt und kommt danach genau einmal.
	id := plan(linked, "2999-08-01", nil)
	box.down = true
	if notices.Assignments(ctx) == nil {
		t.Fatal("Fehler erwartet")
	}
	box.down = false
	deliver("Neuer Einsatz")
	if text := box.order[0].Text; text != "Messe; Halle 1 (Ton), 01.08.2999 bis 03.08.2999. Bitte sagen Sie zu oder ab." {
		t.Fatalf("Text: %s", text)
	}
	deliver()

	// Mehrere Änderungen vor dem Versand ergeben einen Hinweis mit dem letzten Stand.
	status(id, "confirmed")
	status(id, "cancelled")
	deliver("Einsatz abgesagt")
	status(id, "planned")
	deliver("Einsatz neu geplant")
	status(id, "confirmed")
	deliver("Einsatz bestätigt")
	status(id, "active")
	deliver()

	// Die eigene Antwort muss niemand der Person melden.
	own := plan(linked, "2999-08-01", nil)
	deliver("Neuer Einsatz")
	api.as("user").must(200, "POST", "/me/assignments/"+own+"/response", object{"status": "accepted"})
	deliver()
}

func TestReminderTheDayBeforePostgres(t *testing.T) {
	ctx, api := context.Background(), newCrewAPI(t)
	box := &inbox{messages: map[uuid.UUID]notify.Message{}}
	notices := application.NewNotices(postgres.NewNoticeRepo(api.pool), box)
	member, unlinked := api.member("Kim"), api.member("Ohne Konto")
	api.link(member)
	plan := func(who, start, status string) {
		t.Helper()
		api.must(201, "POST", who+"/assignments", object{"project_id": testProject, "role": "Licht", "start_date": start, "status": status, "allow_overlap": true})
	}
	plan(member, "2030-05-02", "planned")
	plan(member, "2030-05-02", "confirmed")
	plan(member, "2030-05-02", "cancelled")
	plan(member, "2030-05-01", "confirmed")
	plan(member, "2030-05-03", "confirmed")
	plan(unlinked, "2030-05-02", "confirmed")

	first, err := notices.Reminders(ctx, "2030-05-01")
	if err != nil || len(first) != 1 {
		t.Fatalf("eine Erinnerung erwartet: %+v %v", first, err)
	}
	if m := first[0]; *m.UserID != api.userID || m.TenantID != api.tenantID || m.Type != "crew_reminder" || m.Title != "Morgen beginnen 2 Einsätze" ||
		m.Text != "02.05.2030: Messe; Halle 1 (Licht), Messe; Halle 1 (Licht). Ihre Zusage steht noch aus." {
		t.Fatalf("Erinnerung: %+v", m)
	}
	// Nach einem Neustart entsteht dieselbe Kennung, am nächsten Tag eine neue.
	again, _ := notices.Reminders(ctx, "2030-05-01")
	next, _ := notices.Reminders(ctx, "2030-05-02")
	if again[0].ID != first[0].ID || len(next) != 1 || next[0].ID == first[0].ID || next[0].Title != "Morgen beginnt Ihr Einsatz" {
		t.Fatalf("Kennungen: %v %v %v", first[0].ID, again[0].ID, next)
	}
	if quiet, err := notices.Reminders(ctx, time.Now().Format(time.DateOnly)); err != nil || len(quiet) != 0 {
		t.Fatalf("nichts anstehend: %v %v", quiet, err)
	}
}
