package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type twoFactorFixture struct {
	pool         *pgxpool.Pool
	repo         *TwoFactorRepo
	auth         *application.AuthService
	tenant, user uuid.UUID
}

const fixturePassword = "fixture-password"

var fixtureSecret = []byte("12345678901234567890")

// newTwoFactorFixture legt ein Konto mit eingeschaltetem zweitem Schritt an.
func newTwoFactorFixture(t *testing.T) *twoFactorFixture {
	t.Helper()
	pool := recoveryPool(t)
	ctx := context.Background()
	f := &twoFactorFixture{pool: pool, repo: NewTwoFactorRepo(pool), tenant: addTenant(t, pool)}
	f.user = addUser(t, pool, f.tenant, "admin")
	hash, err := application.HashPassword(fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET password_hash = $2, email = 'fixture@example.invalid' WHERE id = $1`, f.user, hash); err != nil {
		t.Fatal(err)
	}
	codec, err := maildelivery.NewCodec(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	f.auth = application.NewAuthService(NewUserRepo(pool), NewSessionRepo(pool), NewQRLoginRepo(pool), NewPasswordResetRepo(pool),
		testutil.TestPrivateKey, testutil.TestPublicKey, time.Hour, time.Hour, zerolog.Nop())
	f.auth.SetTwoFactor(application.NewTwoFactorService(f.repo, codec, zerolog.Nop()))
	sealed, err := codec.Seal(f.tenant, "two-factor:v1:"+f.user.String(), fixtureSecret)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := f.repo.SavePending(ctx, f.tenant, f.user, sealed); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := f.repo.Enable(ctx, f.tenant, f.user, sealed, 1, []string{hashOf("AAAA"), hashOf("BBBB")}, uuid.Nil); err != nil || !ok {
		t.Fatal(ok, err)
	}
	return f
}

// appCode rechnet unabhängig vom Dienst, was eine App anzeigt.
func appCode(secret []byte, now time.Time) string {
	mac := hmac.New(sha1.New, secret)
	_ = binary.Write(mac, binary.BigEndian, now.Unix()/30)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:])&0x7fffffff)%1_000_000)
}

func hashOf(seed string) string {
	return (seed + "0000000000000000000000000000000000000000000000000000000000000000")[:64]
}

func (f *twoFactorFixture) login(t *testing.T) string {
	t.Helper()
	result, err := f.auth.Login(context.Background(), f.tenant, application.LoginRequest{Email: "fixture@example.invalid", Password: fixturePassword, TwoFactor: true}, "203.0.113.7", "Test")
	if err != nil || result.Challenge == nil || result.Tokens != nil {
		t.Fatalf("expected a challenge: %+v %v", result, err)
	}
	return result.Challenge.Token
}

// parallel startet alle Versuche gleichzeitig und zählt die Erfolge.
func parallel(count int, attempt func(i int) bool) int64 {
	var succeeded atomic.Int64
	var wait sync.WaitGroup
	start := make(chan struct{})
	for i := range count {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			if attempt(i) {
				succeeded.Add(1)
			}
		}()
	}
	close(start)
	wait.Wait()
	return succeeded.Load()
}

func TestTwoFactor_SameCodeInParallelSignsInOnce(t *testing.T) {
	f := newTwoFactorFixture(t)
	ctx := context.Background()
	challenges := []string{f.login(t), f.login(t), f.login(t), f.login(t)}
	code := appCode(fixtureSecret, time.Now())
	wins := parallel(12, func(i int) bool {
		result, err := f.auth.LoginTwoFactor(ctx, challenges[i%len(challenges)], code, "203.0.113.7", "Test")
		return err == nil && result.Tokens != nil
	})
	if wins != 1 {
		t.Fatalf("%d sign-ins with one code", wins)
	}
	var sessions int
	if err := f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = $1 AND second_factor`, f.user).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatalf("%d sessions, %v", sessions, err)
	}
}

func TestTwoFactorRepo_EverythingIsConsumedOnce(t *testing.T) {
	f := newTwoFactorFixture(t)
	ctx := context.Background()
	claim := func(name string, want int64, attempt func() (bool, error)) {
		t.Helper()
		if got := parallel(10, func(int) bool { ok, err := attempt(); return err == nil && ok }); got != want {
			t.Fatalf("%s: %d, want %d", name, got, want)
		}
	}
	claim("time step", 1, func() (bool, error) { return f.repo.ConsumeStep(ctx, f.tenant, f.user, 50) })
	claim("earlier time step", 0, func() (bool, error) { return f.repo.ConsumeStep(ctx, f.tenant, f.user, 49) })
	claim("step of another company", 0, func() (bool, error) { return f.repo.ConsumeStep(ctx, uuid.New(), f.user, 60) })
	claim("recovery code of another company", 0, func() (bool, error) { return f.repo.ConsumeRecoveryCode(ctx, uuid.New(), f.user, hashOf("AAAA")) })
	claim("recovery code", 1, func() (bool, error) { return f.repo.ConsumeRecoveryCode(ctx, f.tenant, f.user, hashOf("AAAA")) })
	claim("attempts", 4, func() (bool, error) { return f.repo.ReserveAttempt(ctx, f.user, 4, time.Hour) })
	if state, err := f.repo.State(ctx, f.tenant, f.user); err != nil || !state.Enabled || state.RecoveryCodes != 1 {
		t.Fatalf("%+v %v", state, err)
	}

	c := &domain.TwoFactorChallenge{ID: uuid.New(), TenantID: f.tenant, UserID: f.user, TokenHash: hashOf("C1"), Purpose: domain.ChallengeVerify,
		CredentialRef: hashOf("P"), MaxAttempts: 3, ExpiresAt: time.Now().Add(time.Minute)}
	if err := f.repo.CreateChallenge(ctx, c, 5); err != nil {
		t.Fatal(err)
	}
	claim("challenge attempts", 3, func() (bool, error) { got, err := f.repo.ClaimChallenge(ctx, c.TokenHash); return got != nil, err })
	claim("challenge", 1, func() (bool, error) { return f.repo.FinishChallenge(ctx, c.ID) })

	expired := *c
	expired.ID, expired.TokenHash, expired.ExpiresAt = uuid.New(), hashOf("C2"), time.Now().Add(-time.Second)
	if err := f.repo.CreateChallenge(ctx, &expired, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.ClaimChallenge(ctx, expired.TokenHash); !errors.Is(err, domain.ErrTwoFactorExpired) {
		t.Fatalf("expired challenge: %v", err)
	}
}

func TestTwoFactor_OnlyFiveOpenSignIns(t *testing.T) {
	f := newTwoFactorFixture(t)
	first := f.login(t)
	parallel(8, func(int) bool { f.login(t); return true })
	var open int
	if err := f.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM two_factor_challenges WHERE user_id = $1`, f.user).Scan(&open); err != nil || open != 5 {
		t.Fatalf("%d open challenges, %v", open, err)
	}
	if _, err := f.auth.LoginTwoFactor(context.Background(), first, "123456", "203.0.113.7", "Test"); !errors.Is(err, domain.ErrTwoFactorExpired) {
		t.Fatalf("the oldest challenge must be gone: %v", err)
	}
}

func TestTwoFactorRepo_ChangesEndOtherAccess(t *testing.T) {
	f := newTwoFactorFixture(t)
	ctx := context.Background()
	sessions, qr := NewSessionRepo(f.pool), NewQRLoginRepo(f.pool)
	keep := addSession(t, f.pool, f.tenant, f.user, "keep")
	addSession(t, f.pool, f.tenant, f.user, "other")
	stranger := addUser(t, f.pool, f.tenant, "user")
	addSession(t, f.pool, f.tenant, stranger, "stranger")
	token := &domain.QRLoginToken{ID: uuid.New(), TenantID: f.tenant, UserID: f.user, Token: "qr", ExpiresAt: time.Now().Add(time.Minute), SessionID: keep}
	if err := qr.Create(ctx, token); err != nil {
		t.Fatal(err)
	}
	if done, err := f.repo.Remove(ctx, uuid.New(), f.user, keep); err != nil || done {
		t.Fatalf("another company must not remove it: %v %v", done, err)
	}
	if done, err := f.repo.Remove(ctx, f.tenant, f.user, keep); err != nil || !done {
		t.Fatal(done, err)
	}
	for hash, want := range map[string]bool{"keep": true, "other": false, "stranger": true} {
		if _, err := sessions.GetByTokenHash(ctx, hash); (err == nil) != want {
			t.Errorf("session %s: %v", hash, err)
		}
	}
	if _, err := qr.ClaimToken(ctx, "qr"); err == nil {
		t.Error("an open QR code must be void")
	}
}

func TestQRCodeEndsWithTheSessionThatCreatedIt(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	tenant := addTenant(t, pool)
	user := addUser(t, pool, tenant, "user")
	session := addSession(t, pool, tenant, user, "browser")
	repo := NewQRLoginRepo(pool)
	for _, value := range []string{"first", "second"} {
		if err := repo.Create(ctx, &domain.QRLoginToken{ID: uuid.New(), TenantID: tenant, UserID: user, Token: value, ExpiresAt: time.Now().Add(time.Minute), SessionID: session, SecondFactor: true}); err != nil {
			t.Fatal(err)
		}
	}
	if token, err := repo.ClaimToken(ctx, "first"); err != nil || !token.SecondFactor {
		t.Fatalf("%+v %v", token, err)
	}
	if err := NewSessionRepo(pool).Deactivate(ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ClaimToken(ctx, "second"); err == nil {
		t.Fatal("the QR code must end with its session")
	}
}

func TestPasswordResetKeepsTheSecondStep(t *testing.T) {
	f := newTwoFactorFixture(t)
	ctx := context.Background()
	open := f.login(t)
	token, job := recoveryFixture(f.tenant, f.user)
	recovery := NewRecoveryRepo(f.pool)
	if ok, err := recovery.Enqueue(ctx, token, job, time.Minute); err != nil || !ok {
		t.Fatal(ok, err)
	}
	hash, err := application.HashPassword(fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := recovery.Complete(ctx, token.TokenHash, hash); err != nil {
		t.Fatal(err)
	}
	// Die vor dem Zurücksetzen begonnene Anmeldung endet, die neue verlangt weiter den Code.
	if _, err := f.auth.LoginTwoFactor(ctx, open, appCode(fixtureSecret, time.Now()), "203.0.113.7", "Test"); !errors.Is(err, domain.ErrTwoFactorExpired) {
		t.Fatalf("open sign-in: %v", err)
	}
	f.login(t)
}

func TestTwoFactorMandatoryIsPerCompany(t *testing.T) {
	pool := recoveryPool(t)
	ctx := context.Background()
	repo := NewTwoFactorRepo(pool)
	one, two := addTenant(t, pool), addTenant(t, pool)
	if err := repo.SetMandatory(ctx, one, true); err != nil {
		t.Fatal(err)
	}
	for tenant, want := range map[uuid.UUID]bool{one: true, two: false} {
		if got, err := repo.Mandatory(ctx, tenant); err != nil || got != want {
			t.Fatalf("%v %v", got, err)
		}
	}
	if err := repo.SetMandatory(ctx, uuid.New(), true); err == nil {
		t.Fatal("unknown company")
	}
}
