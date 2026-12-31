package postgres

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

func recoveryPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for isolated PostgreSQL recovery tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	schema := pgx.Identifier{"recovery_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = strings.Trim(schema, "\"")
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	return pool
}

func seedRecoveryUser(t *testing.T, pool *pgxpool.Pool) (uuid.UUID, uuid.UUID) {
	t.Helper()
	tenant, user := uuid.New(), uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO tenants(id,name,slug) VALUES($1,'Recovery fixture',$2)`, tenant, tenant.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO users(id,tenant_id,email,password_hash) VALUES($1,$2,'fixture@example.invalid','old-hash')`, user, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO sessions(user_id,token_hash,expires_at) VALUES($1,'refresh-fixture',NOW()+interval '1 day')`, user); err != nil {
		t.Fatal(err)
	}
	return tenant, user
}

func recoveryFixture(tenant, user uuid.UUID) (*domain.PasswordResetToken, *domain.RecoveryJob) {
	token := &domain.PasswordResetToken{ID: uuid.New(), TenantID: tenant, UserID: user, TokenHash: strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", ""), ExpiresAt: time.Now().Add(time.Hour)}
	job := &domain.RecoveryJob{ID: uuid.New(), TenantID: tenant, UserID: user, TokenID: token.ID, Ciphertext: []byte("test-encrypted-fixture"), ExpiresAt: token.ExpiresAt}
	return token, job
}

func recoveryCount(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRecoveryEnqueueAtomicAndCooldown(t *testing.T) {
	pool := recoveryPool(t)
	tenant, user := seedRecoveryUser(t, pool)
	repo := NewRecoveryRepo(pool)
	token, job := recoveryFixture(tenant, user)
	if ok, err := repo.Enqueue(context.Background(), token, job, 2*time.Minute); err != nil || !ok {
		t.Fatalf("enqueue: %v %v", ok, err)
	}
	second, next := recoveryFixture(tenant, user)
	if ok, err := repo.Enqueue(context.Background(), second, next, 2*time.Minute); err != nil || ok {
		t.Fatalf("cooldown: %v %v", ok, err)
	}
	if got := recoveryCount(t, pool, `SELECT count(*) FROM password_recovery_jobs`); got != 1 {
		t.Fatalf("jobs=%d", got)
	}
	// A new repository instance sees the persisted job after process restart.
	claimed, err := NewRecoveryRepo(pool).ClaimDelivery(context.Background(), time.Minute)
	if err != nil || claimed == nil || claimed.ID != job.ID || string(claimed.Ciphertext) != string(job.Ciphertext) {
		t.Fatal("durable job not recovered")
	}
}

func TestRecoveryEnqueueRollsBackTokenOnOutboxFailure(t *testing.T) {
	pool := recoveryPool(t)
	tenant, user := seedRecoveryUser(t, pool)
	repo := NewRecoveryRepo(pool)
	_, err := pool.Exec(context.Background(), `ALTER TABLE password_recovery_jobs ADD CONSTRAINT reject_fixture CHECK (false) NOT VALID`)
	if err != nil {
		t.Fatal(err)
	}
	token, job := recoveryFixture(tenant, user)
	if _, err := repo.Enqueue(context.Background(), token, job, 2*time.Minute); err == nil {
		t.Fatal("expected outbox insertion failure")
	}
	if recoveryCount(t, pool, `SELECT count(*) FROM password_reset_tokens`) != 0 {
		t.Fatal("orphan token survived rollback")
	}
}

func TestRecoveryCompleteConcurrentTokensAndTenantIsolation(t *testing.T) {
	for _, sameToken := range []bool{true, false} {
		t.Run(map[bool]string{true: "same-token", false: "different-tokens"}[sameToken], func(t *testing.T) {
			pool := recoveryPool(t)
			tenant, user := seedRecoveryUser(t, pool)
			_, other := seedRecoveryUser(t, pool)
			repo := NewRecoveryRepo(pool)
			token, job := recoveryFixture(tenant, user)
			if _, err := repo.Enqueue(context.Background(), token, job, 0); err != nil {
				t.Fatal(err)
			}
			second, secondJob := recoveryFixture(tenant, user)
			if _, err := repo.Enqueue(context.Background(), second, secondJob, 0); err != nil {
				t.Fatal(err)
			}
			hashes := []string{token.TokenHash, second.TokenHash}
			if sameToken {
				hashes[1] = hashes[0]
			}
			results := make(chan error, 2)
			var wg sync.WaitGroup
			for _, hash := range hashes {
				wg.Add(1)
				go func(hash string) { defer wg.Done(); results <- repo.Complete(context.Background(), hash, "new-hash") }(hash)
			}
			wg.Wait()
			close(results)
			success := 0
			for err := range results {
				if err == nil {
					success++
				} else if err != domain.ErrResetTokenInvalid {
					t.Fatal(err)
				}
			}
			if success != 1 {
				t.Fatalf("successful resets=%d, want one", success)
			}
			if recoveryCount(t, pool, `SELECT count(*) FROM password_reset_tokens WHERE user_id=$1 AND used=false`, user) != 0 {
				t.Fatal("another recovery token remains usable")
			}
			if recoveryCount(t, pool, `SELECT count(*) FROM sessions WHERE user_id=$1 AND is_active`, user) != 0 {
				t.Fatal("refresh sessions remain active")
			}
			if recoveryCount(t, pool, `SELECT count(*) FROM sessions WHERE user_id=$1 AND is_active`, other) != 1 {
				t.Fatal("other tenant sessions changed")
			}
			if recoveryCount(t, pool, `SELECT count(*) FROM password_recovery_jobs WHERE octet_length(ciphertext)>0`) != 0 {
				t.Fatal("completed recovery secrets retained")
			}
		})
	}
}

func TestRecoveryCompleteRollback(t *testing.T) {
	pool := recoveryPool(t)
	tenant, user := seedRecoveryUser(t, pool)
	repo := NewRecoveryRepo(pool)
	token, job := recoveryFixture(tenant, user)
	if _, err := repo.Enqueue(context.Background(), token, job, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `ALTER TABLE sessions ADD CONSTRAINT fixture_reject_revoke CHECK (is_active) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if err := repo.Complete(context.Background(), token.TokenHash, "new-hash"); err == nil {
		t.Fatal("expected revoke failure")
	}
	if recoveryCount(t, pool, `SELECT count(*) FROM users WHERE id=$1 AND password_hash='old-hash'`, user) != 1 {
		t.Fatal("password changed despite failed transaction")
	}
	if recoveryCount(t, pool, `SELECT count(*) FROM password_reset_tokens WHERE id=$1 AND used=false`, token.ID) != 1 {
		t.Fatal("token consumed despite rollback")
	}
	if recoveryCount(t, pool, `SELECT count(*) FROM password_recovery_jobs WHERE status='pending'`) != 1 {
		t.Fatal("job cancelled despite rollback")
	}
}

func TestRecoveryRejectsExpiredInactiveAndMismatchedScope(t *testing.T) {
	for _, condition := range []string{"expired", "used", "inactive-user", "inactive-tenant", "mismatched-tenant"} {
		t.Run(condition, func(t *testing.T) {
			pool := recoveryPool(t)
			tenant, user := seedRecoveryUser(t, pool)
			repo := NewRecoveryRepo(pool)
			token, job := recoveryFixture(tenant, user)
			if _, err := repo.Enqueue(context.Background(), token, job, 0); err != nil {
				t.Fatal(err)
			}
			queries := map[string]string{
				"expired":           `UPDATE password_reset_tokens SET expires_at=NOW()-interval '1 second'`,
				"used":              `UPDATE password_reset_tokens SET used=true`,
				"inactive-user":     `UPDATE users SET is_active=false`,
				"inactive-tenant":   `UPDATE tenants SET is_active=false`,
				"mismatched-tenant": `UPDATE password_reset_tokens SET tenant_id=gen_random_uuid()`,
			}
			if _, err := pool.Exec(context.Background(), queries[condition]); err != nil {
				t.Fatal(err)
			}
			if err := repo.Complete(context.Background(), token.TokenHash, "new-hash"); err != domain.ErrResetTokenInvalid {
				t.Fatalf("error=%v", err)
			}
			if recoveryCount(t, pool, `SELECT count(*) FROM users WHERE password_hash='old-hash'`) != 1 {
				t.Fatal("invalid token changed password")
			}
		})
	}
}

func TestRecoveryDeliveryLeaseAndExpiry(t *testing.T) {
	pool := recoveryPool(t)
	tenant, user := seedRecoveryUser(t, pool)
	repo := NewRecoveryRepo(pool)
	token, job := recoveryFixture(tenant, user)
	if _, err := repo.Enqueue(context.Background(), token, job, 0); err != nil {
		t.Fatal(err)
	}
	first, err := repo.ClaimDelivery(context.Background(), time.Minute)
	if err != nil || first == nil {
		t.Fatal("first lease unavailable")
	}
	if second, err := repo.ClaimDelivery(context.Background(), time.Minute); err != nil || second != nil {
		t.Fatal("double claim")
	}
	if _, err := pool.Exec(context.Background(), `UPDATE password_recovery_jobs SET lease_until=NOW()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	second, err := NewRecoveryRepo(pool).ClaimDelivery(context.Background(), time.Minute)
	if err != nil || second == nil || second.LeaseID == first.LeaseID {
		t.Fatal("stale process lease not recovered")
	}
	if err := repo.FinishDelivery(context.Background(), first, true, time.Now(), "smtp_accepted"); err != nil {
		t.Fatal(err)
	}
	if recoveryCount(t, pool, `SELECT count(*) FROM password_recovery_jobs WHERE status='pending'`) != 1 {
		t.Fatal("stale lease acknowledged new delivery")
	}
	if err := repo.FinishDelivery(context.Background(), second, false, time.Now(), "smtp_retry"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE password_recovery_jobs SET expires_at=NOW()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if expired, err := repo.ClaimDelivery(context.Background(), time.Minute); err != nil || expired != nil {
		t.Fatal("expired job delivered")
	}
	if recoveryCount(t, pool, `SELECT count(*) FROM password_recovery_jobs WHERE status='expired' AND octet_length(ciphertext)=0`) != 1 {
		t.Fatal("expired secret not scrubbed")
	}
}
