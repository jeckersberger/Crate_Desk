package postgres

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// otherService spielt Crew- oder Projektdienst.
type otherService struct {
	open  []personaldata.Item
	fail  error
	calls int
}

func (o *otherService) Preview(context.Context, string, personaldata.Subject) (personaldata.Overview, error) {
	return personaldata.Overview{Open: o.open, Removes: []string{"Crew-Eintrag"}}, o.fail
}
func (o *otherService) Anonymize(context.Context, string, personaldata.Subject) error {
	o.calls++
	return o.fail
}

func TestAnonymizeUser(t *testing.T) {
	f, ctx, other := newTwoFactorFixture(t), context.Background(), &otherService{}
	users, admin, colleague := NewUserRepo(f.pool), addUser(t, f.pool, f.tenant, "admin"), addUser(t, f.pool, f.tenant, "user")
	session := addSession(t, f.pool, f.tenant, f.user, "hash")
	kept := addSession(t, f.pool, f.tenant, colleague, "hash-2")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE users SET phone='0123', username='erika', first_name='Erika', last_name='Musterfrau' WHERE id=$1`, f.user)
	exec(`INSERT INTO invitations(tenant_id,email,token,invited_by,expires_at) VALUES($1,'Fixture@example.invalid','t1',$2,NOW()),($1,'andere@example.invalid','t2',$3,NOW())`, f.tenant, admin, f.user)
	reset := uuid.New()
	exec(`INSERT INTO password_reset_tokens(id,tenant_id,user_id,token_hash,expires_at) VALUES($1,$2,$3,'h',NOW())`, reset, f.tenant, f.user)
	exec(`INSERT INTO password_recovery_jobs(id,tenant_id,user_id,token_id,ciphertext,expires_at) VALUES($1,$2,$3,$4,'\x01',NOW())`, uuid.New(), f.tenant, f.user, reset)
	exec(`INSERT INTO qr_login_tokens(tenant_id,user_id,token,expires_at,session_id) VALUES($1,$2,'qr',NOW(),$3)`, f.tenant, f.user, session)

	router := chi.NewRouter()
	router.Group(func(r chi.Router) {
		r.Use(testutil.TestJWTMiddleware())
		httphandler.PersonalDataRoutes(application.NewPersonalDataService(users, NewPersonalDataRepo(f.pool), zerolog.Nop(), other))(r)
	})
	as := func(role string, tenant, actor, user uuid.UUID, step, body string) (int, string) {
		request := httptest.NewRequest("POST", "/api/v1/users/"+user.String()+step, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "a@test.example", role))
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.String()
	}
	do := func(want int, step, body string) string {
		t.Helper()
		code, answer := as("admin", f.tenant, admin, f.user, step, body)
		if code != want {
			t.Fatalf("%s: %d statt %d: %s", step, code, want, answer)
		}
		return answer
	}
	confirm := `{"confirm":"Erika Musterfrau"}`
	for _, step := range []string{"/disclosure", "/anonymization/preview", "/anonymization"} {
		for _, role := range []string{"manager", "user", "viewer"} {
			if code, _ := as(role, f.tenant, admin, f.user, step, confirm); code != 403 {
				t.Fatalf("%s %s: %d", role, step, code)
			}
		}
		if code, _ := as("admin", addTenant(t, f.pool), admin, f.user, step, confirm); code != 404 {
			t.Fatalf("fremde Firma %s: %d", step, code)
		}
	}
	answer := do(200, "/disclosure", "")
	for _, want := range []string{"0123", "203.0.113.7", "Fixture@example.invalid", "two_factor_since"} {
		if !strings.Contains(answer, want) {
			t.Fatalf("%q fehlt: %s", want, answer)
		}
	}
	for _, secret := range []string{"password_hash", "$2", "andere@"} {
		if strings.Contains(answer, secret) {
			t.Fatalf("%q gehört nicht in die Auskunft: %s", secret, answer)
		}
	}

	do(409, "/anonymization/preview", "")
	do(409, "/anonymization", confirm) // noch nicht gesperrt
	off, on := false, true
	if err := users.SetAccess(ctx, f.tenant, f.user, domain.AccessChange{Active: &off}); err != nil {
		t.Fatal(err)
	}
	if code, _ := as("admin", f.tenant, f.user, f.user, "/anonymization", confirm); code != 400 {
		t.Fatalf("eigenes Konto: %d", code)
	}
	do(400, "/anonymization", `{"confirm":"Erika"}`)
	other.open = []personaldata.Item{{Label: "Einsatz Messe"}}
	if preview := do(200, "/anonymization/preview", ""); !strings.Contains(preview, "Einsatz Messe") || !strings.Contains(preview, "Crew-Eintrag") {
		t.Fatalf("Vorschau: %s", preview)
	}
	do(409, "/anonymization", confirm)
	other.open, other.fail = nil, domain.ErrTenantNotFound
	do(404, "/anonymization", confirm)
	other.fail = nil
	if other.calls != 0 {
		t.Fatal("anderer Dienst vor der Prüfung geändert")
	}
	do(204, "/anonymization", confirm)
	do(409, "/anonymization", confirm)
	if other.calls != 1 {
		t.Fatalf("Aufrufe: %d", other.calls)
	}

	var row string
	if err := f.pool.QueryRow(ctx, `SELECT to_jsonb(u)::text FROM users u WHERE id=$1`, f.user).Scan(&row); err != nil {
		t.Fatal(err)
	}
	for _, trace := range []string{"rika", "Musterfrau", "0123", "fixture@", `"is_active": true`, `"role": "admin"`} {
		if strings.Contains(row, trace) {
			t.Fatalf("%q ist noch gespeichert: %s", trace, row)
		}
	}
	for table, want := range map[string]int{"sessions": 1, "qr_login_tokens": 0, "password_reset_tokens": 0, "password_recovery_jobs": 0, "user_two_factor": 0, "two_factor_recovery_codes": 0, "invitations": 1} {
		var count int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != want {
			t.Fatalf("%s: %d statt %d %v", table, count, want, err)
		}
	}
	if sessions, err := NewSessionRepo(f.pool).ListActiveForUser(ctx, colleague); err != nil || len(sessions) != 1 || sessions[0].ID != kept {
		t.Fatalf("Sitzung einer anderen Person: %v %v", sessions, err)
	}

	// Das Konto ist endgültig stillgelegt.
	if err := users.SetAccess(ctx, f.tenant, f.user, domain.AccessChange{Active: &on}); !errors.Is(err, domain.ErrUserAnonymized) {
		t.Fatalf("Entsperren: %v", err)
	}
	name := "Neu"
	if _, err := application.NewUserService(users, zerolog.Nop()).Update(ctx, f.user, f.tenant, application.UpdateUserRequest{FirstName: &name}); !errors.Is(err, domain.ErrUserAnonymized) {
		t.Fatalf("Ändern: %v", err)
	}
	if _, err := f.auth.Login(ctx, f.tenant, application.LoginRequest{Email: "geloescht-" + f.user.String() + "@anonymisiert.invalid", Password: fixturePassword}, "", ""); err == nil {
		t.Fatal("Anmeldung möglich")
	}
	// Die frühere Adresse ist wieder frei.
	exec(`UPDATE users SET email='fixture@example.invalid' WHERE id=$1`, colleague)
}
