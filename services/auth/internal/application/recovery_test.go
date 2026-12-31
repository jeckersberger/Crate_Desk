package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"github.com/rs/zerolog"
)

type recoveryUsers struct {
	domain.UserRepository
	user *domain.User
	err  error
}

func (r recoveryUsers) GetByEmail(_ context.Context, tenant uuid.UUID, email string) (*domain.User, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.user == nil || r.user.TenantID != tenant || r.user.Email != email {
		return nil, domain.ErrUserNotFound
	}
	return r.user, nil
}

type memoryRecovery struct {
	token        *domain.PasswordResetToken
	job          *domain.RecoveryJob
	completeHash string
	newPassword  string
	code         string
	enqueueErr   error
	completeErr  error
}

func (r *memoryRecovery) Enqueue(_ context.Context, token *domain.PasswordResetToken, job *domain.RecoveryJob, _ time.Duration) (bool, error) {
	if r.enqueueErr != nil {
		return false, r.enqueueErr
	}
	if r.job != nil {
		return false, nil
	}
	r.token = token
	r.job = job
	return true, nil
}
func (r *memoryRecovery) Complete(_ context.Context, hash, password string) error {
	r.completeHash = hash
	r.newPassword = password
	return r.completeErr
}
func (r *memoryRecovery) ClaimDelivery(_ context.Context, _ time.Duration) (*domain.RecoveryJob, error) {
	if r.job == nil {
		return nil, nil
	}
	r.job.Attempts++
	r.job.LeaseID = uuid.New()
	return r.job, nil
}
func (r *memoryRecovery) FinishDelivery(_ context.Context, _ *domain.RecoveryJob, delivered bool, _ time.Time, code string) error {
	r.code = code
	if delivered {
		r.job = nil
	}
	return nil
}

type recoveryMail struct {
	messages []maildelivery.Message
	tenants  []uuid.UUID
	outcomes []string
}

func (r *recoveryMail) SendRecovery(_ context.Context, tenant uuid.UUID, msg maildelivery.Message) maildelivery.Outcome {
	r.messages = append(r.messages, msg)
	r.tenants = append(r.tenants, tenant)
	status := "accepted"
	if len(r.outcomes) > 0 {
		status = r.outcomes[0]
		r.outcomes = r.outcomes[1:]
	}
	return maildelivery.Outcome{Status: status, Code: "sensitive untrusted server message must not be logged"}
}

func testRecovery(t *testing.T) (*RecoveryService, *memoryRecovery, *recoveryMail, *domain.User, *bytes.Buffer) {
	t.Helper()
	user := &domain.User{ID: uuid.New(), TenantID: uuid.New(), Email: "fixture@example.invalid", IsActive: true}
	repo := &memoryRecovery{}
	sender := &recoveryMail{}
	var logs bytes.Buffer
	codec, err := maildelivery.NewCodec(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewRecoveryService(recoveryUsers{user: user}, repo, codec, sender, "https://warehouse.example.invalid", false, zerolog.New(&logs))
	if err != nil {
		t.Fatal(err)
	}
	return service, repo, sender, user, &logs
}

func TestRecoveryQueueEncryptsTokenAndDeliversStableRetries(t *testing.T) {
	service, repo, sender, user, logs := testRecovery(t)
	if err := service.Request(context.Background(), user.Email, user.TenantID); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 0 {
		t.Fatal("SMTP happened in request path")
	}
	if repo.job == nil || repo.token == nil {
		t.Fatal("token and job missing")
	}
	plain, err := service.codec.Open(user.TenantID, recoveryPurpose(repo.job), repo.job.Ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	var payload recoveryPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatal(err)
	}
	token := strings.Split(payload.URL, "#token=")[1]
	if len(token) != 64 {
		t.Fatal("token entropy length wrong")
	}
	if _, err := hex.DecodeString(token); err != nil {
		t.Fatal(err)
	}
	if repo.token.TokenHash != hashToken(token) {
		t.Fatal("token not stored as hash")
	}
	if bytes.Contains(repo.job.Ciphertext, []byte(token)) || bytes.Contains(repo.job.Ciphertext, []byte(user.Email)) {
		t.Fatal("plaintext recovery data persisted")
	}
	if _, err := service.codec.Open(uuid.New(), recoveryPurpose(repo.job), repo.job.Ciphertext); err == nil {
		t.Fatal("ciphertext crossed tenant boundary")
	}
	sender.outcomes = []string{"failure", "unknown", "accepted"}
	jobID := repo.job.ID
	for i := 0; i < 3; i++ {
		// Reconstructing the worker preserves the durable job and ciphertext.
		restarted, err := NewRecoveryService(service.users, repo, service.codec, sender, service.publicURL, false, zerolog.New(logs))
		if err != nil {
			t.Fatal(err)
		}
		if processed, err := restarted.ProcessOne(context.Background()); err != nil || !processed {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if repo.job != nil {
		t.Fatal("accepted job not acknowledged")
	}
	for _, message := range sender.messages {
		if !strings.Contains(message.TextBody, payload.URL) || message.MessageID != jobID.String()+"@recovery.cratedesk" {
			t.Fatal("retry changed recovery identity")
		}
	}
	for _, tenant := range sender.tenants {
		if tenant != user.TenantID {
			t.Fatal("mail sent using another tenant")
		}
	}
	for _, secret := range []string{token, payload.URL, user.Email, "sensitive untrusted"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("sensitive recovery information logged")
		}
	}
}

func TestRecoveryUnknownInactiveAndCooldownDoNotSend(t *testing.T) {
	service, repo, sender, user, _ := testRecovery(t)
	for _, request := range []struct {
		email  string
		tenant uuid.UUID
	}{{"unknown@example.invalid", user.TenantID}, {user.Email, uuid.New()}} {
		if err := service.Request(context.Background(), request.email, request.tenant); err != nil {
			t.Fatal(err)
		}
	}
	user.IsActive = false
	if err := service.Request(context.Background(), user.Email, user.TenantID); err != nil {
		t.Fatal(err)
	}
	if repo.job != nil || len(sender.messages) != 0 {
		t.Fatal("unknown/inactive request generated delivery")
	}
	user.IsActive = true
	if err := service.Request(context.Background(), user.Email, user.TenantID); err != nil {
		t.Fatal(err)
	}
	id, hash := repo.job.ID, repo.token.TokenHash
	if err := service.Request(context.Background(), user.Email, user.TenantID); err != nil {
		t.Fatal(err)
	}
	if repo.job.ID != id || repo.token.TokenHash != hash {
		t.Fatal("cooldown rotated pending token")
	}
}

func TestRecoveryCorruptPayloadNeverSends(t *testing.T) {
	service, repo, sender, user, _ := testRecovery(t)
	if err := service.Request(context.Background(), user.Email, user.TenantID); err != nil {
		t.Fatal(err)
	}
	repo.job.Ciphertext[0] ^= 1
	if _, err := service.ProcessOne(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 0 || repo.code != "recovery_payload_invalid" {
		t.Fatal("corrupt recovery credential reached sender")
	}
}

func TestRecoveryResetUsesAtomicRepository(t *testing.T) {
	service, repo, _, _, logs := testRecovery(t)
	auth := &AuthService{recovery: service, logger: zerolog.New(logs)}
	token := strings.Repeat("ab", 32)
	if err := auth.ResetPassword(context.Background(), token, "New-fixture-password"); err != nil {
		t.Fatal(err)
	}
	if repo.completeHash != hashToken(token) || !VerifyPassword(repo.newPassword, "New-fixture-password") {
		t.Fatal("atomic repository did not receive hashed credentials")
	}
	for _, candidate := range []string{"", strings.Repeat("x", 64), strings.Repeat("a", 65)} {
		if err := auth.ResetPassword(context.Background(), candidate, "New-fixture-password"); err != domain.ErrResetTokenInvalid {
			t.Fatal("invalid token accepted")
		}
	}
	if err := auth.ResetPassword(context.Background(), token, strings.Repeat("a", 129)); err != domain.ErrWeakPassword {
		t.Fatal("unbounded password accepted")
	}
	repo.completeErr = domain.ErrResetTokenInvalid
	if err := auth.ResetPassword(context.Background(), token, "New-fixture-password"); err != domain.ErrResetTokenInvalid {
		t.Fatal("invalid token error lost")
	}
	if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), "New-fixture-password") {
		t.Fatal("reset credentials logged")
	}
}

func TestRecoveryPublicURLValidation(t *testing.T) {
	for _, raw := range []string{"", "http://warehouse.example.invalid", "https://user:pass@example.invalid", "https://example.invalid?next=x", "https://example.invalid#x", "https://example.invalid/path", "//example.invalid", "http://localhost", "javascript:alert(1)"} {
		if _, err := validateRecoveryURL(raw, false); err == nil {
			t.Fatalf("accepted unsafe public URL %q", raw)
		}
	}
	for _, raw := range []string{"http://localhost:3000", "http://127.0.0.1:3000", "http://[::1]:3000", "http://192.168.1.20:8090", "http://nas.local", "https://warehouse.example.invalid/"} {
		if _, err := validateRecoveryURL(raw, true); err != nil {
			t.Fatalf("valid URL rejected: %v", err)
		}
	}
	for _, raw := range []string{"http://localhost.attacker.invalid", "http://nas.local.attacker.invalid", "http://203.0.113.5", "http://nas"} {
		if _, err := validateRecoveryURL(raw, true); err == nil {
			t.Fatalf("public address without HTTPS accepted: %q", raw)
		}
	}
}

func TestRecoveryDependencyFailuresAreRetryableAndSanitized(t *testing.T) {
	service, repo, _, user, logs := testRecovery(t)
	auth := &AuthService{recovery: service, logger: zerolog.New(logs)}
	repo.enqueueErr = errors.New("database error with confidential detail")
	if err := auth.ForgotPassword(context.Background(), user.Email, user.TenantID); err != domain.ErrRecoveryUnavailable {
		t.Fatal("enqueue failure reported as accepted")
	}
	service.users = recoveryUsers{user: user, err: errors.New("database unavailable with confidential detail")}
	if err := auth.ForgotPassword(context.Background(), user.Email, user.TenantID); err != domain.ErrRecoveryUnavailable {
		t.Fatal("lookup failure reported as unknown account")
	}
	auth.recovery = nil
	if err := auth.ForgotPassword(context.Background(), user.Email, user.TenantID); err != domain.ErrRecoveryUnavailable {
		t.Fatal("missing recovery dependency reported as accepted")
	}
	if strings.Contains(logs.String(), "confidential") {
		t.Fatal("raw repository error logged")
	}
}
