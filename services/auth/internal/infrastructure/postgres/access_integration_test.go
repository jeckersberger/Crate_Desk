package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

func addUser(t *testing.T, pool *pgxpool.Pool, tenant uuid.UUID, role string) uuid.UUID {
	t.Helper()
	user := &domain.User{ID: uuid.New(), TenantID: tenant, PasswordHash: "x", FirstName: "Test", LastName: "Person", Role: role, IsActive: true}
	user.Email = user.ID.String() + "@example.invalid"
	if err := NewUserRepo(pool).Create(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	return user.ID
}

func addTenant(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO tenants(id,name,slug) VALUES($1,'Firma',$2)`, id, id.String()); err != nil {
		t.Fatal(err)
	}
	return id
}

func addSession(t *testing.T, pool *pgxpool.Pool, tenant, user uuid.UUID, hash string) uuid.UUID {
	t.Helper()
	session := &domain.Session{ID: uuid.New(), UserID: user, TenantID: tenant, TokenHash: hash, IPAddress: "203.0.113.7", UserAgent: "Test",
		LastActivity: time.Now(), IsActive: true, ExpiresAt: time.Now().Add(time.Hour)}
	if err := NewSessionRepo(pool).Create(context.Background(), session); err != nil {
		t.Fatal(err)
	}
	return session.ID
}

func TestKnownAddress(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewSessionRepo(pool)
	tenant := addTenant(t, pool)
	user, other := addUser(t, pool, tenant, "user"), addUser(t, pool, tenant, "user")
	session := addSession(t, pool, tenant, user, "hash")
	if err := repo.Deactivate(ctx, session); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		user    uuid.UUID
		address string
		since   time.Time
		want    bool
	}{
		{user, "203.0.113.7", time.Now().Add(-time.Hour), true},
		{user, "203.0.113.8", time.Now().Add(-time.Hour), false},
		{user, "203.0.113.7", time.Now().Add(time.Hour), false},
		{other, "203.0.113.7", time.Now().Add(-time.Hour), false},
	} {
		if known, err := repo.KnownAddress(ctx, tc.user, tc.address, tc.since); err != nil || known != tc.want {
			t.Fatalf("%s: %v %v", tc.address, known, err)
		}
	}
}

func TestStartPasswordFlagEndsWithOwnPassword(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewUserRepo(pool)
	id := uuid.New()
	user := &domain.User{ID: id, TenantID: addTenant(t, pool), Email: id.String() + "@example.invalid", PasswordHash: "x", Role: "user", IsActive: true, MustChangePassword: true}
	if err := repo.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetByID(ctx, id); err != nil || !got.MustChangePassword {
		t.Fatalf("flag missing: %v", err)
	}
	if err := repo.UpdatePassword(ctx, id, "y"); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetByID(ctx, id); err != nil || got.MustChangePassword {
		t.Fatalf("flag must be cleared: %v", err)
	}
}

func TestSetAccess_LastAdminAndTenantIsolation(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewUserRepo(pool)
	tenant, foreign := addTenant(t, pool), addTenant(t, pool)
	admin, worker := addUser(t, pool, tenant, "admin"), addUser(t, pool, tenant, "user")
	addUser(t, pool, foreign, "admin")
	viewer, adminRole, inactive, active := "viewer", "admin", false, true

	for name, change := range map[string]domain.AccessChange{"demote": {Role: &viewer}, "lock": {Active: &inactive}} {
		if err := repo.SetAccess(ctx, tenant, admin, change); !errors.Is(err, domain.ErrLastAdmin) {
			t.Fatalf("%s: expected ErrLastAdmin, got %v", name, err)
		}
	}
	if err := repo.SetAccess(ctx, foreign, worker, domain.AccessChange{Role: &adminRole}); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("a foreign tenant must not change the user: %v", err)
	}
	addSession(t, pool, tenant, worker, "worker-hash")
	if err := repo.SetAccess(ctx, tenant, worker, domain.AccessChange{Role: &adminRole}); err != nil {
		t.Fatal(err)
	}
	if sessions, err := NewSessionRepo(pool).ListActiveForUser(ctx, worker); err != nil || len(sessions) != 0 {
		t.Fatalf("a role change must end sessions: %d %v", len(sessions), err)
	}
	if err := repo.SetAccess(ctx, tenant, admin, domain.AccessChange{Active: &inactive}); err != nil {
		t.Fatalf("a second admin allows locking the first: %v", err)
	}
	// The locked admin does not count: the remaining one is protected again.
	if err := repo.SetAccess(ctx, tenant, worker, domain.AccessChange{Role: &viewer}); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin, got %v", err)
	}
	if err := repo.SetAccess(ctx, tenant, admin, domain.AccessChange{Active: &active}); err != nil {
		t.Fatal(err)
	}
}

func TestSetAccess_TwoAdminsCannotRemoveEachOther(t *testing.T) {
	pool := recoveryPool(t)
	repo := NewUserRepo(pool)
	viewer := "viewer"
	for round := 0; round < 10; round++ {
		tenant := addTenant(t, pool)
		admins := []uuid.UUID{addUser(t, pool, tenant, "admin"), addUser(t, pool, tenant, "admin")}
		results := make([]error, 2)
		var group sync.WaitGroup
		for i, id := range admins {
			group.Add(1)
			go func() {
				defer group.Done()
				results[i] = repo.SetAccess(context.Background(), tenant, id, domain.AccessChange{Role: &viewer})
			}()
		}
		group.Wait()
		if (results[0] == nil) == (results[1] == nil) {
			t.Fatalf("exactly one change may succeed: %v", results)
		}
	}
}

func TestSessionRepo_RotateAndRevoke(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewSessionRepo(pool)
	tenant := addTenant(t, pool)
	user, stranger := addUser(t, pool, tenant, "user"), addUser(t, pool, tenant, "user")
	here, other := addSession(t, pool, tenant, user, "here"), addSession(t, pool, tenant, user, "other")
	addSession(t, pool, tenant, stranger, "stranger")

	if ok, err := repo.RotateTokenHash(ctx, here, "here", "here-2"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := repo.RotateTokenHash(ctx, here, "here", "here-3"); err != nil || ok {
		t.Fatal("an old hash must not rotate again", err)
	}
	if ok, err := repo.DeactivateForUser(ctx, stranger, other); err != nil || ok {
		t.Fatal("a stranger must not end the session", err)
	}
	if count, err := repo.DeactivateOthers(ctx, user, here); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if ok, err := repo.RotateTokenHash(ctx, other, "other", "revived"); err != nil || ok {
		t.Fatal("a revoked session must not be revived", err)
	}
	if left, err := repo.ListActiveForUser(ctx, stranger); err != nil || len(left) != 1 {
		t.Fatal("other users keep their sessions", err)
	}
}

func TestSetupRepo_CompleteIsAtomic(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewSetupRepo(pool)
	state := &domain.SetupState{ID: uuid.New(), TokenHash: "hash"}
	if err := repo.ReplaceState(ctx, state); err != nil {
		t.Fatal(err)
	}
	tenant := &domain.Tenant{ID: uuid.New(), Name: "Firma", Slug: "firma", AddressCountry: "DE", Currency: "EUR", Locale: "de-DE", Timezone: "Europe/Berlin", IsActive: true}
	broken := &domain.User{ID: uuid.New(), TenantID: uuid.New(), Email: "a@example.invalid", PasswordHash: "x", Role: "admin", IsActive: true}
	if err := repo.Complete(ctx, state, tenant, broken); err == nil {
		t.Fatal("an administrator of an unknown tenant must fail")
	}
	broken.TenantID = tenant.ID
	if err := repo.Complete(ctx, state, tenant, broken); err != nil {
		t.Fatalf("the failed attempt must be repeatable: %v", err)
	}
	if err := repo.Complete(ctx, state, tenant, broken); !errors.Is(err, domain.ErrSetupComplete) {
		t.Fatalf("expected ErrSetupComplete, got %v", err)
	}
	stored, err := NewTenantRepo(pool).GetByID(ctx, tenant.ID)
	if err != nil || stored.Currency != "EUR" || stored.AddressCountry != "DE" {
		t.Fatalf("%+v %v", stored, err)
	}
}

// Imported or seeded data has accounts but no finished setup row. A stranger
// must not be able to create an administrator there.
func TestSetupRepo_ExistingAccountsCloseSetup(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewSetupRepo(pool)
	if state, err := repo.GetState(ctx); err != nil || state != nil {
		t.Fatalf("an empty system is open for setup: %+v %v", state, err)
	}
	open := &domain.SetupState{ID: uuid.New(), TokenHash: "hash"}
	if err := repo.ReplaceState(ctx, open); err != nil {
		t.Fatal(err)
	}
	if state, err := repo.GetState(ctx); err != nil || state == nil || state.IsComplete {
		t.Fatalf("a started setup stays open: %+v %v", state, err)
	}
	next := &domain.SetupState{ID: uuid.New(), TokenHash: "next"}
	if err := repo.ReplaceState(ctx, next); err != nil {
		t.Fatal(err)
	}
	if state, err := repo.GetState(ctx); err != nil || state == nil || state.TokenHash != "next" {
		t.Fatalf("a new token replaces the unused one: %+v %v", state, err)
	}
	open = next
	addUser(t, pool, addTenant(t, pool), "user")
	if state, err := repo.GetState(ctx); err != nil || state == nil || !state.IsComplete {
		t.Fatalf("an account closes the started setup: %+v %v", state, err)
	}
	tenant := &domain.Tenant{ID: uuid.New(), Name: "Fremd", Slug: "fremd", AddressCountry: "DE", Currency: "EUR", Locale: "de-DE", Timezone: "Europe/Berlin", IsActive: true}
	admin := &domain.User{ID: uuid.New(), TenantID: tenant.ID, Email: "x@example.invalid", PasswordHash: "x", Role: "admin", IsActive: true}
	if err := repo.Complete(ctx, open, tenant, admin); !errors.Is(err, domain.ErrSetupComplete) {
		t.Fatalf("expected ErrSetupComplete, got %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM setup_state`); err != nil {
		t.Fatal(err)
	}
	if state, err := repo.GetState(ctx); err != nil || state == nil || !state.IsComplete {
		t.Fatalf("accounts without a setup row close the setup too: %+v %v", state, err)
	}
}

func TestListNames_ActiveUsersOfOneTenant(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewUserRepo(pool)
	tenant, foreign := addTenant(t, pool), addTenant(t, pool)
	active, locked := addUser(t, pool, tenant, "user"), addUser(t, pool, tenant, "admin")
	unnamed := addUser(t, pool, tenant, "admin")
	addUser(t, pool, foreign, "admin")
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active=false WHERE id=$1`, locked); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET first_name=NULL,last_name=' ' WHERE id=$1`, unnamed); err != nil {
		t.Fatal(err)
	}
	names, err := repo.ListNames(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]string{}
	for _, name := range names {
		got[name.ID] = name.Name
	}
	if len(got) != 2 || got[active] != "Test Person" || got[unnamed] != "Ohne Namen" {
		t.Fatalf("names: %+v", got)
	}
}

func TestUserLanguageIsStored(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewUserRepo(pool)
	tenant := addTenant(t, pool)
	id := addUser(t, pool, tenant, "user")
	user, err := repo.GetByIDAndTenant(ctx, id, tenant)
	if err != nil || user.Language != "" {
		t.Fatalf("nothing chosen yet: %q, %v", user.Language, err)
	}
	user.Language = "en"
	if err := repo.Update(ctx, user); err != nil {
		t.Fatal(err)
	}
	if user, err = repo.GetByID(ctx, id); err != nil || user.Language != "en" {
		t.Fatalf("language %q, %v", user.Language, err)
	}
}
