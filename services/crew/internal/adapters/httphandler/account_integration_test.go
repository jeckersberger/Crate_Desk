package httphandler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/infrastructure/authclient"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/infrastructure/postgres"
)

type object = map[string]any

// emptyPool creates an isolated schema in the disposable test database.
func emptyPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL crew tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "crew_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
	})
	return pool
}

// accountPool returns a schema with all migrations applied.
func accountPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := emptyPool(t)
	if err := database.RunMigrations(context.Background(), pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	return pool
}

type accountAPI struct {
	t        *testing.T
	router   http.Handler
	pool     *pgxpool.Pool
	accounts map[string]object // Antworten des nachgestellten Auth-Dienstes
	authCode *int
	tenantID uuid.UUID
	userID   uuid.UUID
	role     string
}

func newAccountAPI(t *testing.T) accountAPI {
	pool := accountPool(t)
	accounts, authCode := map[string]object{}, 0
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account := accounts[strings.TrimPrefix(r.URL.Path, "/api/v1/users/")]
		switch {
		case !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "):
			w.WriteHeader(http.StatusUnauthorized)
		case authCode != 0:
			w.WriteHeader(authCode)
		case account == nil:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(object{"error": object{"message": "not found"}})
		default:
			_ = json.NewEncoder(w).Encode(object{"data": account, "error": nil})
		}
	}))
	t.Cleanup(auth.Close)
	repo, log := postgres.NewCrewMemberRepo(pool), zerolog.Nop()
	noop := func(next http.Handler) http.Handler { return next }
	health := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	router := httphandler.NewRouter(httphandler.NewCrewHandler(application.NewCrewService(repo, log), log),
		httphandler.NewAssignmentHandler(nil, log), httphandler.NewQualificationHandler(nil, log), httphandler.NewTimeTrackingHandler(nil, log),
		httphandler.NewAvailabilityHandler(nil, log), httphandler.NewAvailabilityBlockHandler(nil, log), httphandler.NewSkillMatchHandler(nil, log),
		httphandler.NewBookingRequestHandler(nil, log), httphandler.NewAccountHandler(application.NewAccountService(repo, authclient.New(auth.URL), log)),
		health, health, testutil.TestJWTMiddleware(), noop, noop, noop)
	return accountAPI{t: t, router: router, pool: pool, accounts: accounts, authCode: &authCode, tenantID: uuid.New(), userID: uuid.New(), role: "admin"}
}

func (a accountAPI) call(method, path string, body any) (int, any, string) {
	req := testutil.WithAuth(testutil.NewJSONRequest(method, "/api/v1/crew"+path, body), a.userID, a.tenantID, "admin@example.test", a.role)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	var envelope struct {
		Data  any
		Error *struct{ Message string }
	}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			a.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
		}
	}
	if envelope.Error != nil {
		return w.Code, nil, envelope.Error.Message
	}
	return w.Code, envelope.Data, ""
}

func (a accountAPI) must(status int, method, path string, body any) any {
	a.t.Helper()
	code, data, message := a.call(method, path, body)
	if code != status {
		a.t.Fatalf("%s %s: status %d (%s), want %d", method, path, code, message, status)
	}
	return data
}

func (a accountAPI) member(name string) string {
	a.t.Helper()
	created := a.must(201, "POST", "/", object{"first_name": name, "last_name": "Test", "email": "fahrer@example.test"}).(object)
	if value, ok := created["user_id"]; !ok || value != nil {
		a.t.Fatalf("new members have no account: %v", created)
	}
	return "/" + created["id"].(string)
}

func (a accountAPI) account(active bool) string {
	id := uuid.NewString()
	a.accounts[id] = object{"id": id, "tenant_id": a.tenantID, "email": "fahrer@example.test", "is_active": active}
	return id
}

func TestIntegration_AccountLink(t *testing.T) {
	a := newAccountAPI(t)
	member, other, first, second := a.member("Kim"), a.member("Alex"), a.account(true), a.account(true)
	linked := func(path string, want any) {
		t.Helper()
		if got := a.must(200, "GET", path, nil).(object)["user_id"]; got != want {
			t.Fatalf("user_id %v, want %v", got, want)
		}
	}
	link := func(id any) object { return object{"user_id": id} }

	if got := a.must(200, "PUT", member+"/account", link(first)).(object); got["user_id"] != first {
		t.Fatalf("linked: %v", got)
	}
	linked(member, first)
	a.must(200, "PUT", member+"/account", link(first)) // unverändert, also kein Eintrag
	if code, _, message := a.call("PUT", other+"/account", link(first)); code != 409 || !strings.Contains(message, "bereits") {
		t.Fatalf("taken account: %d %s", code, message)
	}
	linked(other, nil)

	// Stammdaten ändern die Verknüpfung nie, auch nicht über einen mitgeschickten Wert.
	a.must(200, "PUT", member, object{"phone": "123", "user_id": second})
	linked(member, first)
	if code, _, message := a.call("DELETE", member, nil); code != 409 || !strings.Contains(message, "lösen") {
		t.Fatalf("delete linked member: %d %s", code, message)
	}

	a.must(200, "PUT", member+"/account", link(second))
	a.must(200, "PUT", member+"/account", link(nil))
	linked(member, nil)
	events := a.must(200, "GET", member+"/account-events", nil).([]any)
	want := [][2]any{{second, nil}, {first, second}, {nil, first}}
	if len(events) != len(want) {
		t.Fatalf("log: %v", events)
	}
	for i, change := range want {
		event := events[i].(object)
		if event["old_user_id"] != change[0] || event["new_user_id"] != change[1] || event["actor_id"] != a.userID.String() ||
			event["actor_email"] != "admin@example.test" || event["created_at"] == nil {
			t.Errorf("entry %d: %v, want %v", i, event, change)
		}
	}
	a.must(204, "DELETE", member, nil)
	if n := len(a.must(200, "GET", member+"/account-events", nil).([]any)); n != 3 {
		t.Fatalf("log must survive the member: %d", n)
	}
	for _, statement := range []string{`UPDATE crew_member_account_events SET actor_email = ''`, `DELETE FROM crew_member_account_events`} {
		if _, err := a.pool.Exec(context.Background(), statement); err == nil || !strings.Contains(err.Error(), "immutable") {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func TestIntegration_AccountLinkIsChecked(t *testing.T) {
	a := newAccountAPI(t)
	member, active := a.member("Kim"), a.account(true)
	foreign := uuid.NewString()
	a.accounts[foreign] = object{"id": foreign, "tenant_id": uuid.New(), "is_active": true}
	for name, body := range map[string]any{
		"unknown": object{"user_id": uuid.New()}, "inactive": object{"user_id": a.account(false)}, "other tenant": object{"user_id": foreign},
		"missing field": object{}, "wrong field": object{"user_id": active, "email": "x"}, "no uuid": object{"user_id": "kim"},
		"empty": object{"user_id": ""}, "nil uuid": object{"user_id": uuid.Nil},
	} {
		if code, _, message := a.call("PUT", member+"/account", body); code != 400 {
			t.Errorf("%s: %d %s", name, code, message)
		}
	}
	for _, role := range []string{"manager", "user", "viewer"} {
		reader := a
		reader.role = role
		reader.must(403, "PUT", member+"/account", object{"user_id": active})
		reader.must(403, "PUT", member+"/account", object{"user_id": nil})
		reader.must(403, "GET", member+"/account-events", nil)
	}
	otherTenant := a
	otherTenant.tenantID = uuid.New()
	otherTenant.must(404, "PUT", member+"/account", object{"user_id": nil})
	a.must(404, "PUT", "/"+uuid.NewString()+"/account", object{"user_id": active})
	for code, want := range map[int]int{500: 503, 404: 503, 401: 401, 403: 403} {
		*a.authCode = code
		if got, _, message := a.call("PUT", member+"/account", object{"user_id": active}); got != want {
			t.Errorf("auth service %d: %d %s, want %d", code, got, message, want)
		}
	}
	*a.authCode = 0
	if got := a.must(200, "GET", member, nil).(object)["user_id"]; got != nil {
		t.Fatalf("rejected links must not be stored: %v", got)
	}
	if n := len(otherTenant.must(200, "GET", member+"/account-events", nil).([]any)); n != 0 {
		t.Fatalf("log of another tenant: %d", n)
	}
}

func TestIntegration_AccountLinkIsUniqueUnderLoad(t *testing.T) {
	a := newAccountAPI(t)
	account := a.account(true)
	paths := []string{a.member("A"), a.member("B"), a.member("C"), a.member("D")}
	codes, wg := make([]int, len(paths)), sync.WaitGroup{}
	for i, path := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _, _ = a.call("PUT", path+"/account", object{"user_id": account})
		}()
	}
	wg.Wait()
	count := map[int]int{}
	for _, code := range codes {
		count[code]++
	}
	if count[200] != 1 || count[409] != 3 {
		t.Fatalf("exactly one link expected: %v", codes)
	}
	var events int
	if err := a.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM crew_member_account_events`).Scan(&events); err != nil || events != 1 {
		t.Fatalf("log entries: %d %v", events, err)
	}
}
