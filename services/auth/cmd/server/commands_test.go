package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/postgres"
)

func commandPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	schema := "command_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.RunMigrations(ctx, pool, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	return pool
}

// Der Weg für den einzigen Administrator, der Handy und Codes verloren hat.
func TestTwoFactorResetCommand(t *testing.T) {
	type entry struct {
		Action, Step string
		EntityID     uuid.UUID `json:"entity_id"`
	}
	var recorded []entry
	audit := httptest.NewServer(middleware.JWTAuthWithKey(testutil.TestPublicKey)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e entry
		if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
			t.Error(err)
		}
		recorded = append(recorded, e)
		w.WriteHeader(http.StatusNoContent)
	})))
	t.Cleanup(audit.Close)
	t.Setenv("AUDIT_SERVICE_URL", audit.URL)

	ctx, pool := context.Background(), commandPool(t)
	users, factors := postgres.NewUserRepo(pool), postgres.NewTwoFactorRepo(pool)
	add := func(slug string) *domain.User {
		company := &domain.Tenant{ID: uuid.New(), Name: "Firma", Slug: slug, Settings: json.RawMessage("{}")}
		if err := postgres.NewTenantRepo(pool).Create(ctx, company); err != nil {
			t.Fatal(err)
		}
		tenant := company.ID
		user := &domain.User{ID: uuid.New(), TenantID: tenant, Email: "chef@example.invalid", PasswordHash: "x", Role: "admin", IsActive: true}
		if err := users.Create(ctx, user); err != nil {
			t.Fatal(err)
		}
		if ok, err := factors.SavePending(ctx, tenant, user.ID, []byte("verschluesselt")); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if ok, err := factors.Enable(ctx, tenant, user.ID, []byte("verschluesselt"), 1, []string{"code-" + slug}, uuid.Nil); err != nil || !ok {
			t.Fatal(ok, err)
		}
		return user
	}
	wanted, other := add("firma-a"), add("firma-b")
	enabled := func(user *domain.User) (on bool) {
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_two_factor WHERE user_id = $1 AND enabled_at IS NOT NULL)`, user.ID).Scan(&on); err != nil {
			t.Fatal(err)
		}
		return on
	}
	run := func(args ...string) error {
		return runCommand(ctx, args, pool, testutil.TestPrivateKey, testutil.TestPublicKey)
	}

	for _, args := range [][]string{{"anderes"}, {"two-factor-reset", "firma-a"}, {"two-factor-reset", "unbekannt", wanted.Email}, {"two-factor-reset", "firma-a", "niemand@example.invalid"}} {
		if err := run(args...); err == nil || strings.Contains(err.Error(), "Datenbank") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if !enabled(wanted) || len(recorded) != 0 {
		t.Fatal("ein falscher Aufruf hat etwas geändert")
	}
	if err := run("two-factor-reset", "firma-a", wanted.Email); err != nil {
		t.Fatal(err)
	}
	if enabled(wanted) || !enabled(other) {
		t.Error("nur das genannte Konto darf zurückgesetzt sein")
	}
	if len(recorded) != 1 || recorded[0].EntityID != wanted.ID || recorded[0].Step != "two-factor/reset" {
		t.Errorf("Protokoll = %+v", recorded)
	}
	// Ein zweiter Aufruf ist harmlos und erzeugt keinen Eintrag.
	if err := run("two-factor-reset", "firma-a", wanted.Email); err != nil || len(recorded) != 1 {
		t.Error(err, len(recorded))
	}
}
