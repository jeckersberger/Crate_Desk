package application

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

const (
	// Kontingent falscher App-Codes für bekannte Adressen und angemeldete Personen. Für
	// fremde Adressen gilt die Sperre gegen Passwortraten, die hier nicht greift.
	codeAttempts      = 20
	codeAttemptWindow = 24 * time.Hour
)

// TwoFactorSetup zeigt die App-Einrichtung einmalig an.
type TwoFactorSetup struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

// TwoFactorService verwaltet Schlüssel und Codes; Anmeldung und Sitzungen bleiben beim AuthService.
type TwoFactorService struct {
	repo   domain.TwoFactorRepository
	codec  *maildelivery.Codec
	logger zerolog.Logger
	now    func() time.Time
}

func NewTwoFactorService(repo domain.TwoFactorRepository, codec *maildelivery.Codec, logger zerolog.Logger) *TwoFactorService {
	return &TwoFactorService{repo: repo, codec: codec, logger: logger, now: time.Now}
}

// SetClock ersetzt die Uhr in Tests.
func (s *TwoFactorService) SetClock(now func() time.Time) { s.now = now }

// Eigener Zweck je Konto: Ein Schlüssel lässt sich weder als SMTP-Passwort noch bei
// einer anderen Person entschlüsseln.
func twoFactorPurpose(userID uuid.UUID) string { return "two-factor:v1:" + userID.String() }

// Start erzeugt einen neuen Schlüssel, der erst mit einem gültigen Code gilt.
func (s *TwoFactorService) Start(ctx context.Context, user *domain.User) (*TwoFactorSetup, error) {
	secret, err := newTOTPSecret()
	if err != nil {
		return nil, fmt.Errorf("two factor secret failed: %w", err)
	}
	sealed, err := s.codec.Seal(user.TenantID, twoFactorPurpose(user.ID), secret)
	if err != nil {
		return nil, fmt.Errorf("two factor encryption failed: %w", err)
	}
	saved, err := s.repo.SavePending(ctx, user.TenantID, user.ID, sealed)
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, domain.ErrTwoFactorActive
	}
	return &TwoFactorSetup{Secret: totpBase32.EncodeToString(secret), URI: totpURI(secret, user.Email)}, nil
}

// Enable prüft den ersten Code und liefert die Wiederherstellungscodes. confirm läuft nach
// der Prüfung und vor dem Einschalten und kann es noch verhindern.
func (s *TwoFactorService) Enable(ctx context.Context, user *domain.User, input string, keep uuid.UUID, confirm func() error) ([]string, error) {
	sealed, err := s.repo.Secret(ctx, user.TenantID, user.ID, false)
	if err != nil {
		return nil, err
	}
	if sealed == nil {
		return nil, domain.ErrTwoFactorNoSetup
	}
	secret, err := s.codec.Open(user.TenantID, twoFactorPurpose(user.ID), sealed)
	if err != nil {
		return nil, domain.ErrTwoFactorNoSetup
	}
	code, recovery, ok := readCode(input)
	if !ok || recovery {
		return nil, domain.ErrTwoFactorCode
	}
	step, ok := matchTOTP(secret, code, s.now())
	if !ok {
		return nil, domain.ErrTwoFactorCode
	}
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, fmt.Errorf("recovery codes failed: %w", err)
	}
	if confirm != nil {
		if err := confirm(); err != nil {
			return nil, err
		}
	}
	enabled, err := s.repo.Enable(ctx, user.TenantID, user.ID, sealed, step, hashes, keep)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, domain.ErrTwoFactorNoSetup
	}
	s.logger.Info().Str("user_id", user.ID.String()).Msg("two factor sign-in enabled")
	return codes, nil
}

// Check prüft einen App-Code oder Wiederherstellungscode und verbraucht ihn. Mit limited
// zählt das Kontingent je Konto; es gilt nur für App-Codes, damit ein
// Wiederherstellungscode immer weiterhilft.
func (s *TwoFactorService) Check(ctx context.Context, user *domain.User, input string, limited bool) error {
	code, recovery, ok := readCode(input)
	if !ok {
		return domain.ErrTwoFactorCode
	}
	if recovery {
		used, err := s.repo.ConsumeRecoveryCode(ctx, user.TenantID, user.ID, hashToken(code))
		if err != nil {
			return err
		}
		if !used {
			return domain.ErrTwoFactorCode
		}
		return s.repo.ResetAttempts(ctx, user.ID)
	}
	if limited {
		allowed, err := s.repo.ReserveAttempt(ctx, user.ID, codeAttempts, codeAttemptWindow)
		if err != nil {
			return err
		}
		if !allowed {
			s.logger.Warn().Str("user_id", user.ID.String()).Msg("two factor attempts exhausted")
			return domain.ErrTwoFactorPaused
		}
	}
	sealed, err := s.repo.Secret(ctx, user.TenantID, user.ID, true)
	if err != nil {
		return err
	}
	if sealed == nil {
		return domain.ErrTwoFactorInactive
	}
	secret, err := s.codec.Open(user.TenantID, twoFactorPurpose(user.ID), sealed)
	if err != nil {
		s.logger.Error().Str("user_id", user.ID.String()).Msg("two factor secret cannot be decrypted; was SMTP_ENCRYPTION_KEY changed?")
		return domain.ErrTwoFactorUnavailable
	}
	step, ok := matchTOTP(secret, code, s.now())
	if !ok {
		return domain.ErrTwoFactorCode
	}
	consumed, err := s.repo.ConsumeStep(ctx, user.TenantID, user.ID, step)
	if err != nil {
		return err
	}
	if !consumed {
		return domain.ErrTwoFactorCode
	}
	return s.repo.ResetAttempts(ctx, user.ID)
}

// ReplaceCodes macht alle bisherigen Wiederherstellungscodes ungültig.
func (s *TwoFactorService) ReplaceCodes(ctx context.Context, user *domain.User, keep uuid.UUID) ([]string, error) {
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, fmt.Errorf("recovery codes failed: %w", err)
	}
	if err := s.repo.ReplaceCodes(ctx, user.TenantID, user.ID, hashes, keep); err != nil {
		return nil, err
	}
	return codes, nil
}
