package postgres

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
)

// Runs the real router against the real database, because the search failed only there.
func TestCustomerRequestsAnswerWithoutServerErrors(t *testing.T) {
	pool := customerPool(t)
	if err := database.RunMigrations(context.Background(), pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	log := zerolog.Nop()
	pass := func(next http.Handler) http.Handler { return next }
	ok := func(http.ResponseWriter, *http.Request) {}
	router := httphandler.NewRouter(
		httphandler.NewCustomerHandler(application.NewCustomerService(NewCustomerRepo(pool), log), log),
		httphandler.NewContactHandler(application.NewContactService(NewContactRepo(pool), NewNoteRepo(pool), log), log),
		ok, ok, testutil.TestJWTMiddleware(), pass, pass, pass)
	tenant, foreign := uuid.New(), uuid.New()
	call := func(tenant uuid.UUID, method, path, body string) (int, []byte) {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "a@test.example", "admin"))
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.Bytes()
	}
	id := ""
	for _, name := range []string{"Licht_Ton GmbH", "Licht Ton GmbH", `Pfad\Bau`, "Rabatt 50% AG"} {
		body, _ := json.Marshal(map[string]string{"company_name": name})
		code, answer := call(tenant, "POST", "/api/v1/customers/", string(body))
		if code != 201 {
			t.Fatalf("create %q: %d %s", name, code, answer)
		}
		var created struct{ Data struct{ ID string } }
		_ = json.Unmarshal(answer, &created)
		id = created.Data.ID
	}
	search := func(tenant uuid.UUID, path, text string) int {
		t.Helper()
		code, answer := call(tenant, "GET", path+url.QueryEscape(text), "")
		var list struct{ Meta struct{ Total int } }
		if err := json.Unmarshal(answer, &list); code != 200 || err != nil {
			t.Fatalf("search %q: %d %s", text, code, answer)
		}
		return list.Meta.Total
	}
	for text, want := range map[string]int{"licht_ton": 1, "licht": 2, "_": 1, "%": 1, `\`: 1, "50%": 1, "%ton%": 0, "'; DROP TABLE customers; --": 0, "  licht ton ": 1} {
		for _, path := range []string{"/api/v1/customers/?search=", "/api/v1/customers/search?q="} {
			if got := search(tenant, path, text); got != want {
				t.Errorf("%s %q finds %d, want %d", path, text, got, want)
			}
		}
	}
	if got := search(foreign, "/api/v1/customers/?search=", "licht"); got != 0 {
		t.Errorf("foreign tenant finds %d", got)
	}

	// Names behind references come with one request, archived customers included.
	if code, answer := call(tenant, "DELETE", "/api/v1/customers/"+id, ""); code >= 300 {
		t.Fatalf("archive: %d %s", code, answer)
	}
	if got := search(tenant, "/api/v1/customers/?ids=", id+","+uuid.NewString()); got != 1 {
		t.Errorf("ids find %d, want the archived customer", got)
	}
	if got := search(foreign, "/api/v1/customers/?ids=", id); got != 0 {
		t.Errorf("foreign tenant finds %d by id", got)
	}
	if code, _ := call(tenant, "GET", "/api/v1/customers/?ids=", ""); code != 400 {
		t.Errorf("empty selection: %d", code)
	}
	if code, answer := call(tenant, "PUT", "/api/v1/customers/"+id, `{"is_active":true}`); code != 200 {
		t.Fatalf("restore: %d %s", code, answer)
	}

	if code, answer := call(tenant, "PUT", "/api/v1/customers/"+id, `{"discount_bp":1250}`); code != 200 {
		t.Fatalf("discount: %d %s", code, answer)
	}
	if code, answer := call(tenant, "GET", "/api/v1/customers/"+id, ""); code != 200 || !strings.Contains(string(answer), `"discount_bp":1250`) {
		t.Errorf("stored discount: %d %s", code, answer)
	}

	for _, tc := range []struct{ name, method, path, body string }{
		{"null byte", "GET", "/api/v1/customers/?search=%00", ""},
		{"invalid UTF-8", "GET", "/api/v1/customers/?search=%ff", ""},
		{"null byte in q", "GET", "/api/v1/customers/search?q=a%00", ""},
		{"huge page", "GET", "/api/v1/customers/?page=9223372036854775807&per_page=100", ""},
		{"no ID", "GET", "/api/v1/customers/abc", ""},
		{"unknown ID", "GET", "/api/v1/customers/" + uuid.NewString(), ""},
		{"broken JSON", "POST", "/api/v1/customers/", "{"},
		{"wrong type", "POST", "/api/v1/customers/", `{"company_name":5}`},
		{"empty name", "PUT", "/api/v1/customers/" + id, `{"company_name":" "}`},
		{"long number", "PUT", "/api/v1/customers/" + id, `{"customer_number":"` + strings.Repeat("1", 51) + `"}`},
		{"contact without customer", "POST", "/api/v1/contacts/", `{"first_name":"A","last_name":"B"}`},
		{"contact with bad ID", "POST", "/api/v1/contacts/", `{"customer_id":"x","first_name":"A","last_name":"B"}`},
		{"empty contact", "POST", "/api/v1/contacts/", `{"customer_id":"` + id + `"}`},
		{"note for nobody", "POST", "/api/v1/contacts/" + uuid.NewString() + "/notes", `{"content":"x"}`},
	} {
		if code, answer := call(tenant, tc.method, tc.path, tc.body); code < 400 || code > 499 {
			t.Errorf("%s: %d %s", tc.name, code, answer)
		}
	}
}
