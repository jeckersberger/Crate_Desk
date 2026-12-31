package postgres

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/peer"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/infrastructure/peers"
)

// neighbours spielt Projekt- und Rechnungsdienst und merkt sich die Aufrufe.
type neighbours struct {
	*httptest.Server
	documents map[string]string // Status -> Liste
	projects  string
	down      bool
	anonymize []string
	tokens    map[string]bool
}

func newNeighbours(t *testing.T) *neighbours {
	n := &neighbours{documents: map[string]string{}, projects: `{"open":[],"removes":["Projektangaben"],"keeps":["Projektname"]}`, tokens: map[string]bool{}}
	n.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.tokens[r.Header.Get("Authorization")] = true
		if n.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/api/v1/projects/personal-data/anonymize":
			n.anonymize = append(n.anonymize, string(body))
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/v1/projects/personal-data/preview":
			_, _ = io.WriteString(w, `{"data":`+n.projects+`}`)
		default:
			list := n.documents[r.URL.Path[len("/api/v1/"):]+"/"+r.URL.Query().Get("status")]
			if list == "" {
				list = "[]"
			}
			_, _ = io.WriteString(w, `{"data":`+list+`}`)
		}
	}))
	t.Cleanup(n.Close)
	return n
}

func TestAnonymizeCustomerAndContact(t *testing.T) {
	pool, ctx := customerPool(t), context.Background()
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	log, near := zerolog.Nop(), newNeighbours(t)
	customers, contacts, notes := NewCustomerRepo(pool), NewContactRepo(pool), NewNoteRepo(pool)
	pass := func(next http.Handler) http.Handler { return next }
	ok := func(http.ResponseWriter, *http.Request) {}
	client := peer.New(near.URL, "Die Rechnungsverwaltung")
	router := httphandler.NewRouter(
		httphandler.NewCustomerHandler(application.NewCustomerService(customers, log), log),
		httphandler.NewContactHandler(application.NewContactService(contacts, notes, log), log),
		ok, ok, testutil.TestJWTMiddleware(), pass, pass, pass,
		httphandler.PersonalDataRoutes(application.NewPersonalDataService(customers, contacts, notes, NewPersonalDataRepo(pool), peers.New(client, client), log)))
	tenant := uuid.New()
	as := func(role string, tenant uuid.UUID, method, path string, body any) (int, string) {
		raw, _ := json.Marshal(body)
		request := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(string(raw)))
		request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "a@test.example", role))
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.String()
	}
	admin := func(want int, method, path string, body any) string {
		t.Helper()
		code, answer := as("admin", tenant, method, path, body)
		if code != want {
			t.Fatalf("%s %s: %d statt %d: %s", method, path, code, want, answer)
		}
		return answer
	}
	created := func(path string, body map[string]any) string {
		t.Helper()
		var answer struct{ Data struct{ ID string } }
		_ = json.Unmarshal([]byte(admin(201, "POST", path, body)), &answer)
		return answer.Data.ID
	}
	id := created("/customers/", map[string]any{"company_name": "Erika  Musterfrau", "customer_number": "K-7", "email": "erika@example.test",
		"phone": "0123", "billing_address_street": "Musterweg 1", "tax_number": "12/345", "notes": "Geheimnotiz"})
	other := created("/customers/", map[string]any{"company_name": "Andere GmbH"})
	person := created("/contacts/", map[string]any{"customer_id": id, "first_name": "Max", "last_name": "Muster", "email": "max@example.test"})
	second := created("/contacts/", map[string]any{"customer_id": id, "first_name": "Eva", "last_name": "Beispiel"})
	kept := created("/contacts/", map[string]any{"customer_id": other, "first_name": "Bleibt", "last_name": "Hier"})
	admin(201, "POST", "/contacts/"+person+"/notes", map[string]any{"content": "Telefonnotiz"})

	// Rollen und Firma
	for _, path := range []string{"/customers/" + id, "/contacts/" + person} {
		for _, step := range []string{"/disclosure", "/anonymization/preview", "/anonymization"} {
			for _, role := range []string{"manager", "user", "viewer"} {
				if code, _ := as(role, tenant, "POST", path+step, map[string]any{"confirm": "Max Muster"}); code != 403 {
					t.Fatalf("%s %s%s: %d", role, path, step, code)
				}
			}
			if code, _ := as("admin", uuid.New(), "POST", path+step, map[string]any{"confirm": "Max Muster"}); code != 404 {
				t.Fatalf("fremde Firma %s%s: %d", path, step, code)
			}
		}
	}

	// Auskunft
	if answer := admin(200, "POST", "/customers/"+id+"/disclosure", nil); !strings.Contains(answer, "Geheimnotiz") || !strings.Contains(answer, "Telefonnotiz") || !strings.Contains(answer, "Beispiel") {
		t.Fatalf("Auskunft unvollständig: %s", answer)
	}
	if answer := admin(200, "POST", "/contacts/"+person+"/disclosure", nil); !strings.Contains(answer, "Telefonnotiz") || strings.Contains(answer, "Beispiel") || strings.Contains(answer, "Geheimnotiz") {
		t.Fatalf("Auskunft Kontakt: %s", answer)
	}

	// Offene Vorgänge verhindern es, ein ausgefallener Dienst auch.
	confirm := map[string]any{"confirm": "Erika Musterfrau"}
	near.documents["invoices/open"] = `[{"id":"` + uuid.NewString() + `","invoice_number":"RE-9"}]`
	near.documents["quotes/sent"] = `[{"id":"` + uuid.NewString() + `","quote_number":"AN-1","valid_until":"2001-01-01"},{"id":"` + uuid.NewString() + `","quote_number":"AN-2"}]`
	preview := admin(200, "POST", "/customers/"+id+"/anonymization/preview", nil)
	if !strings.Contains(preview, "RE-9") || !strings.Contains(preview, "AN-2") || strings.Contains(preview, "AN-1") || !strings.Contains(preview, "Aufbewahrungspflicht") || !strings.Contains(preview, "Projektangaben") {
		t.Fatalf("Vorschau: %s", preview)
	}
	admin(409, "POST", "/customers/"+id+"/anonymization", confirm)
	near.documents = map[string]string{}
	near.projects = `{"open":[{"kind":"project","id":"` + uuid.NewString() + `","label":"P","reason":"läuft"}]}`
	admin(409, "POST", "/customers/"+id+"/anonymization", confirm)
	admin(409, "POST", "/contacts/"+person+"/anonymization", map[string]any{"confirm": "Max Muster"})
	near.projects, near.down = `{}`, true
	admin(503, "POST", "/customers/"+id+"/anonymization", confirm)
	near.down = false
	for _, wrong := range []string{"", "erika musterfrau", "Erika"} {
		admin(400, "POST", "/customers/"+id+"/anonymization", map[string]any{"confirm": wrong})
	}
	if len(near.anonymize) != 0 {
		t.Fatal("Projekte vor der Prüfung geändert")
	}

	// Kontakt
	admin(204, "POST", "/contacts/"+person+"/anonymization", map[string]any{"confirm": "Max Muster"})
	admin(404, "GET", "/contacts/"+person, nil)
	admin(200, "GET", "/contacts/"+second, nil)
	if len(near.anonymize) != 1 || !strings.Contains(near.anonymize[0], "max@example.test") {
		t.Fatalf("Projekte: %v", near.anonymize)
	}

	// Kunde
	admin(204, "POST", "/customers/"+id+"/anonymization", confirm)
	admin(409, "POST", "/customers/"+id+"/anonymization", confirm)
	admin(409, "PUT", "/customers/"+id, map[string]any{"is_active": true})
	admin(400, "POST", "/contacts/", map[string]any{"customer_id": id, "first_name": "Neu", "last_name": "Neu"})
	admin(404, "GET", "/contacts/"+second, nil)
	admin(200, "GET", "/contacts/"+kept, nil)
	answer := admin(200, "GET", "/customers/"+id, nil)
	if !strings.Contains(answer, "Anonymisierter Kunde K-7") || !strings.Contains(answer, "anonymized_at") {
		t.Fatalf("Kunde: %s", answer)
	}
	var row string
	if err := pool.QueryRow(ctx, `SELECT to_jsonb(c)::text || (SELECT count(*) FROM contact_notes) FROM customers c WHERE id=$1`, id).Scan(&row); err != nil {
		t.Fatal(err)
	}
	for _, trace := range []string{"Erika", "erika@", "Musterweg", "12/345", "Geheimnotiz", "0123"} {
		if strings.Contains(row, trace) {
			t.Fatalf("%q ist noch gespeichert: %s", trace, row)
		}
	}
	if !strings.HasSuffix(row, "}0") {
		t.Fatalf("Notizen noch vorhanden: %s", row)
	}
	if near.tokens[""] {
		t.Fatal("Aufruf ohne Anmeldenachweis")
	}
}
