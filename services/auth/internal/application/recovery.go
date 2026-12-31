package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"github.com/rs/zerolog"
)

type RecoverySender interface {
	SendRecovery(context.Context, uuid.UUID, maildelivery.Message) maildelivery.Outcome
}

type RecoveryService struct {
	users     domain.UserRepository
	repo      domain.RecoveryRepository
	codec     *maildelivery.Codec
	sender    RecoverySender
	publicURL string
	logger    zerolog.Logger
}

type recoveryPayload struct {
	Recipient string `json:"recipient"`
	URL       string `json:"url"`
}

func NewRecoveryService(users domain.UserRepository, repo domain.RecoveryRepository, codec *maildelivery.Codec,
	sender RecoverySender, publicURL string, allowLocalHTTP bool, logger zerolog.Logger) (*RecoveryService, error) {
	base, err := validateRecoveryURL(publicURL, allowLocalHTTP)
	if err != nil {
		return nil, err
	}
	if codec == nil || sender == nil || repo == nil || users == nil {
		return nil, errors.New("recovery dependencies are required")
	}
	return &RecoveryService{users: users, repo: repo, codec: codec, sender: sender, publicURL: base, logger: logger}, nil
}

func validateRecoveryURL(raw string, allowLocalHTTP bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", errors.New("PUBLIC_APP_URL must be an absolute trusted HTTPS application URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && allowLocalHTTP && localHost(u.Hostname())) {
		return "", errors.New("PUBLIC_APP_URL requires HTTPS (HTTP in the local network needs PUBLIC_APP_URL_ALLOW_LOCAL_HTTP=true)")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("PUBLIC_APP_URL must specify the application origin without a path")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// localHost accepts the same local addresses as the scanner app: this machine, private networks and local names.
func localHost(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	host = strings.ToLower(host)
	return host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".lan")
}

func recoveryPurpose(job *domain.RecoveryJob) string {
	return "recovery:v1:" + job.UserID.String() + ":" + job.TokenID.String() + ":" + job.ID.String()
}

// SetRecovery installs the durable implementation before serving requests.
func (s *AuthService) SetRecovery(recovery *RecoveryService) { s.recovery = recovery }

// ForgotPassword deliberately returns the same accepted result for unknown,
// inactive, throttled and pending-delivery accounts. No token is ever logged.
func (s *AuthService) ForgotPassword(ctx context.Context, email string, tenantID uuid.UUID) error {
	if s.recovery == nil {
		return domain.ErrRecoveryUnavailable
	}
	if err := s.recovery.Request(ctx, email, tenantID); err != nil {
		s.logger.Error().Str("code", "recovery_enqueue_failed").Msg("recovery request could not be queued")
		return domain.ErrRecoveryUnavailable
	}
	return nil
}

func (s *RecoveryService) Request(ctx context.Context, email string, tenantID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	user, err := s.users.GetByEmail(ctx, tenantID, email)
	if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, domain.ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return domain.ErrRecoveryUnavailable
	}
	if user == nil || user.TenantID != tenantID {
		return domain.ErrRecoveryUnavailable
	}
	if !user.IsActive {
		return nil
	}
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return errors.New("recovery entropy unavailable")
	}
	token := hex.EncodeToString(bytes)
	expires := time.Now().UTC().Add(time.Hour)
	record := &domain.PasswordResetToken{ID: uuid.New(), TenantID: tenantID, UserID: user.ID, TokenHash: hashToken(token), ExpiresAt: expires}
	job := &domain.RecoveryJob{ID: uuid.New(), TenantID: tenantID, UserID: user.ID, TokenID: record.ID, ExpiresAt: expires}
	payload, err := json.Marshal(recoveryPayload{Recipient: user.Email, URL: s.publicURL + "/reset-password#token=" + token})
	if err != nil {
		return errors.New("recovery payload unavailable")
	}
	job.Ciphertext, err = s.codec.Seal(tenantID, recoveryPurpose(job), payload)
	if err != nil {
		return errors.New("recovery encryption unavailable")
	}
	_, err = s.repo.Enqueue(ctx, record, job, 2*time.Minute)
	return err
}

func (s *AuthService) ResetPassword(ctx context.Context, token, newPassword string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if len(token) != 64 {
		return domain.ErrResetTokenInvalid
	}
	if _, err := hex.DecodeString(token); err != nil {
		return domain.ErrResetTokenInvalid
	}
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	if len(newPassword) > 128 {
		return domain.ErrWeakPassword
	}
	if s.recovery == nil {
		return domain.ErrRecoveryUnavailable
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return domain.ErrRecoveryUnavailable
	}
	if err := s.recovery.repo.Complete(ctx, hashToken(token), hash); err != nil {
		if errors.Is(err, domain.ErrResetTokenInvalid) {
			return domain.ErrResetTokenInvalid
		}
		return domain.ErrRecoveryUnavailable
	}
	s.logger.Info().Msg("password reset completed; refresh sessions revoked")
	return nil
}

// Run processes durable leases. A cancelled process leaves any unacknowledged
// lease available after expiry; the next process retries the original credential.
func (s *RecoveryService) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		processed, err := s.ProcessOne(ctx)
		if err != nil {
			s.logger.Warn().Str("code", "recovery_worker_failed").Msg("recovery delivery remains queued")
		}
		if processed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *RecoveryService) ProcessOne(ctx context.Context) (bool, error) {
	claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	job, err := s.repo.ClaimDelivery(claimCtx, time.Minute)
	cancel()
	if err != nil || job == nil {
		return false, err
	}
	plain, err := s.codec.Open(job.TenantID, recoveryPurpose(job), job.Ciphertext)
	var payload recoveryPayload
	code := "recovery_payload_invalid"
	accepted := false
	if err == nil && json.Unmarshal(plain, &payload) == nil && time.Now().Before(job.ExpiresAt) {
		deliveryCtx, stop := context.WithTimeout(ctx, 30*time.Second)
		// A stable Message-ID permits mail systems to identify retries. SMTP
		// cannot guarantee exactly-once delivery when its final ACK is lost.
		result := s.sender.SendRecovery(deliveryCtx, job.TenantID, maildelivery.Message{
			To: payload.Recipient, Subject: "CrateDesk Passwort zurücksetzen",
			TextBody:  fmt.Sprintf("Für Ihr Konto wurde ein neues Passwort angefordert. Öffnen Sie diesen Link: %s\n\nDer Link gilt bis %s und kann einmal verwendet werden. Falls Sie dies nicht angefordert haben, ignorieren Sie diese Nachricht.", payload.URL, job.ExpiresAt.UTC().Format(time.RFC3339)),
			MessageID: job.ID.String() + "@recovery.cratedesk",
		})
		stop()
		accepted = result.Status == "accepted"
		switch result.Status {
		case "accepted":
			code = "smtp_accepted"
		case "unknown":
			code = "smtp_unknown"
		default:
			code = "smtp_retry"
		}
	}
	delay := 15 * time.Second
	for i := 1; i < job.Attempts && delay < 5*time.Minute; i++ {
		delay *= 2
	}
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	next := time.Now().Add(delay)
	if next.After(job.ExpiresAt) {
		next = job.ExpiresAt
	}
	finishCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if err := s.repo.FinishDelivery(finishCtx, job, accepted, next, code); err != nil {
		return true, err
	}
	s.logger.Info().Str("job_id", job.ID.String()).Str("code", code).Msg("recovery delivery attempt completed")
	return true, nil
}

// EmailChanged informs the previous address in the background. A missing mail
// setup does not block the change; the attempt is logged.
func (s *RecoveryService) EmailChanged(tenantID uuid.UUID, previous, current string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		result := s.sender.SendRecovery(ctx, tenantID, maildelivery.Message{
			To: previous, Subject: "CrateDesk: Ihre Anmeldeadresse wurde geändert",
			TextBody: fmt.Sprintf("Die Anmeldung zu Ihrem CrateDesk-Konto läuft ab sofort über %s statt über diese Adresse.\n\n"+
				"Waren Sie das nicht, wenden Sie sich bitte umgehend an Ihren Administrator.", maskAddress(current)),
			MessageID: uuid.NewString() + "@account.cratedesk",
		})
		s.logger.Info().Str("status", result.Status).Msg("notice about changed address sent")
	}()
}

// maskAddress keeps the new address recognisable without revealing it completely.
func maskAddress(address string) string {
	name, host, found := strings.Cut(address, "@")
	if !found || name == "" {
		return "eine andere Adresse"
	}
	first := []rune(name)[0]
	return string(first) + "…@" + host
}
