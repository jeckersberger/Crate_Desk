package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func TestPersonalDataInProjectsAndTasks(t *testing.T) {
	f, ctx := newTaskFixture(t), context.Background()
	projects, store := NewProjectRepo(f.pool), NewPersonalDataRepo(f.pool)
	tenant, customer, user := f.project.TenantID, uuid.New(), uuid.New()
	add := func(tenant uuid.UUID, name, status, contact, email string) uuid.UUID {
		t.Helper()
		lat := 48.1
		p := &domain.Project{ID: uuid.New(), TenantID: tenant, Name: name, ProjectNumber: uuid.NewString()[:8], Status: status, Currency: "EUR", CustomerID: &customer,
			ContactName: contact, ContactEmail: email, ContactPhone: "0123", VenueName: "Privathaus", VenueAddress: "Musterweg 1", VenueLat: &lat, VenueLng: &lat,
			Description: "Geburtstag", Notes: "Schlüssel bei Erika"}
		if err := projects.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	old := add(tenant, "Feier", "archived", "Max Muster", "max@example.test")
	running := add(tenant, "Laufend", "completed", "Eva Beispiel", "")
	foreign := add(uuid.New(), "Fremd", "archived", "Max Muster", "max@example.test")
	f.add("Erledigt", func(task *domain.Task) {
		task.CustomerID, task.CustomerName, task.AssigneeID, task.AssigneeName = &customer, "Erika Musterfrau", &user, "Jo Technik"
		task.CreatedBy, task.CreatedByName = user, "Jo Technik"
		task.SetStatus(domain.TaskDone, user, "Jo Technik", task.CreatedAt)
	}, nil)
	open := f.add("Offen", func(task *domain.Task) { task.AssigneeID, task.AssigneeName = &user, "Jo Technik" }, nil)

	byCustomer, byUser := personaldata.Subject{CustomerID: &customer}, personaldata.Subject{UserID: &user}
	contact := personaldata.Subject{CustomerID: &customer, Contact: &personaldata.Contact{Name: "max muster"}}
	fields := func(id uuid.UUID) (all string) {
		t.Helper()
		if err := f.pool.QueryRow(ctx, `SELECT concat_ws('|',contact_name,contact_email,contact_phone,venue_name,venue_address,venue_lat,description,notes) FROM projects WHERE id=$1`, id).Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	preview, err := store.Preview(ctx, tenant, byCustomer)
	if err != nil || len(preview.Open) != 1 || preview.Open[0].ID != running || preview.Open[0].Reason != "Noch nicht abgerechnet" || len(preview.Keeps) != 3 {
		t.Fatalf("Vorschau Kunde: %+v %v", preview, err)
	}
	if err := store.Anonymize(ctx, tenant, byCustomer); !errors.Is(err, personaldata.ErrOpenItems) || fields(old) == "" {
		t.Fatalf("offenes Projekt übergangen: %v", err)
	}
	if err := store.Anonymize(ctx, tenant, byUser); !errors.Is(err, personaldata.ErrOpenItems) {
		t.Fatalf("offene Aufgabe übergangen: %v", err)
	}

	// Kontakt: nur seine Angaben, nur in dieser Firma
	if preview, err := store.Preview(ctx, tenant, contact); err != nil || len(preview.Open) != 0 || len(preview.Removes) != 1 {
		t.Fatalf("Vorschau Kontakt: %+v %v", preview, err)
	}
	if err := store.Anonymize(ctx, tenant, contact); err != nil || fields(old) != "Privathaus|Musterweg 1|48.1000000|Geburtstag|Schlüssel bei Erika" {
		t.Fatalf("Kontakt: %q %v", fields(old), err)
	}

	if _, err := f.pool.Exec(ctx, `UPDATE projects SET status='invoiced' WHERE id=$1`, running); err != nil {
		t.Fatal(err)
	}
	for range 2 { // wiederholbar
		if err := store.Anonymize(ctx, tenant, byCustomer); err != nil {
			t.Fatal(err)
		}
	}
	if fields(old) != "" || fields(running) != "" || fields(foreign) == "" {
		t.Fatalf("Projekte: %q %q %q", fields(old), fields(running), fields(foreign))
	}
	if err := f.Delete(ctx, tenant, open.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Anonymize(ctx, tenant, byUser); err != nil {
		t.Fatal(err)
	}
	var names string
	if err := f.pool.QueryRow(ctx, `SELECT concat_ws('|',customer_name,assignee_name,created_by_name,completed_by_name) FROM tasks WHERE title='Erledigt'`).Scan(&names); err != nil {
		t.Fatal(err)
	}
	if names != "|Ehemalige Person|Ehemalige Person|Ehemalige Person" {
		t.Fatalf("Aufgabe: %q", names)
	}
	admin := domain.TaskScope{TenantID: tenant, UserID: uuid.New(), All: true}
	if titles := f.titles(admin, domain.TaskFilter{View: domain.TaskViewDone, CustomerID: &customer}); len(titles) != 1 {
		t.Fatalf("Aufgaben des Kunden: %v", titles)
	}
	none := uuid.New()
	if titles := f.titles(admin, domain.TaskFilter{View: domain.TaskViewDone, CustomerID: &none}); len(titles) != 0 {
		t.Fatalf("Aufgaben eines anderen Kunden: %v", titles)
	}
}
