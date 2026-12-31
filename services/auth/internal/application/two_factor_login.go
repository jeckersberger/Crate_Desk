package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

const (
	challengeVerifyTTL = 5 * time.Minute
	challengeSetupTTL  = 15 * time.Minute // die App muss vielleicht erst installiert werden
	verifyAttempts     = 5
	setupAttempts      = 20
	openChallenges     = 5
)

// LoginResult enthält entweder Tokens oder die Zwischenkennung für den zweiten Schritt.
type LoginResult struct {
	Tokens    *TokenPair
	User      *domain.User
	Challenge *LoginChallenge
	// RecoveryCodes gibt es nur, wenn die Anmeldung den zweiten Schritt eingerichtet hat.
	RecoveryCodes []string
}

// LoginChallenge weist nach, dass das Passwort richtig war. Sie berechtigt nur zum zweiten Schritt.
type LoginChallenge struct {
	Token         string    `json:"challenge"`
	ExpiresAt     time.Time `json:"expires_at"`
	SetupRequired bool      `json:"setup_required"`
}

// SetTwoFactor installiert den zweiten Schritt. Ohne ihn gelingt keine Anmeldung.
func (s *AuthService) SetTwoFactor(twoFactor *TwoFactorService) { s.twoFactor = twoFactor }

func (s *AuthService) twoFactorState(ctx context.Context, user *domain.User) (domain.TwoFactorState, error) {
	if s.twoFactor == nil {
		return domain.TwoFactorState{}, errors.New("two factor service is not configured")
	}
	state, err := s.twoFactor.repo.State(ctx, user.TenantID, user.ID)
	if err != nil {
		return state, fmt.Errorf("two factor state failed: %w", err)
	}
	state.Mandatory = state.Mandatory && domain.TwoFactorRole(user.Role)
	return state, nil
}

// secondStep antwortet nach richtigem Passwort: nil, wenn kein zweiter Schritt nötig ist.
func (s *AuthService) secondStep(ctx context.Context, user *domain.User, supported bool) (*LoginChallenge, error) {
	state, err := s.twoFactorState(ctx, user)
	if err != nil {
		return nil, err
	}
	if !state.Enabled && !state.Mandatory {
		return nil, nil
	}
	if !supported {
		if state.Enabled {
			return nil, domain.ErrTwoFactorUseQR
		}
		return nil, domain.ErrTwoFactorSetupInBrowser
	}
	token, err := generateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("challenge generation failed: %w", err)
	}
	challenge := &domain.TwoFactorChallenge{ID: uuid.New(), TenantID: user.TenantID, UserID: user.ID, TokenHash: hashToken(token),
		Purpose: domain.ChallengeVerify, CredentialRef: hashToken(user.PasswordHash), MaxAttempts: verifyAttempts, ExpiresAt: time.Now().Add(challengeVerifyTTL)}
	if !state.Enabled {
		challenge.Purpose, challenge.MaxAttempts, challenge.ExpiresAt = domain.ChallengeSetup, setupAttempts, time.Now().Add(challengeSetupTTL)
	}
	if err := s.twoFactor.repo.CreateChallenge(ctx, challenge, openChallenges); err != nil {
		return nil, fmt.Errorf("challenge storage failed: %w", err)
	}
	return &LoginChallenge{Token: token, ExpiresAt: challenge.ExpiresAt, SetupRequired: !state.Enabled}, nil
}

// challengeUser lädt das Konto zur Zwischenkennung. Ein gesperrtes Konto oder ein
// inzwischen geändertes Passwort beendet die Anmeldung.
func (s *AuthService) challengeUser(ctx context.Context, challenge *domain.TwoFactorChallenge, purpose string) (*domain.User, error) {
	if challenge == nil || challenge.Purpose != purpose {
		return nil, domain.ErrTwoFactorExpired
	}
	user, err := s.userRepo.GetByIDAndTenant(ctx, challenge.UserID, challenge.TenantID)
	if err != nil || !user.IsActive || hashToken(user.PasswordHash) != challenge.CredentialRef {
		return nil, domain.ErrTwoFactorExpired
	}
	return user, nil
}

// LoginTwoFactor beendet die Anmeldung mit App-Code oder Wiederherstellungscode.
func (s *AuthService) LoginTwoFactor(ctx context.Context, token, code, ipAddress, userAgent string) (*LoginResult, error) {
	challenge, err := s.twoFactor.repo.ClaimChallenge(ctx, hashToken(token))
	if err != nil {
		return nil, err
	}
	user, err := s.challengeUser(ctx, challenge, domain.ChallengeVerify)
	if err != nil {
		return nil, err
	}
	known := s.knownAddress(ctx, user.ID, ipAddress)
	if user.IsLocked() && !known {
		return nil, domain.ErrAccountLocked
	}
	if err := s.twoFactor.Check(ctx, user, code, known); err != nil {
		if errors.Is(err, domain.ErrTwoFactorCode) && !known {
			s.countFailedLogin(ctx, user)
		}
		return nil, err
	}
	if err := s.finishChallenge(ctx, challenge); err != nil {
		return nil, err
	}
	return s.completeLogin(ctx, user, ipAddress, userAgent, true)
}

func (s *AuthService) finishChallenge(ctx context.Context, challenge *domain.TwoFactorChallenge) error {
	finished, err := s.twoFactor.repo.FinishChallenge(ctx, challenge.ID)
	if err != nil {
		return err
	}
	if !finished {
		return domain.ErrTwoFactorExpired
	}
	return nil
}

// LoginTwoFactorSetup beginnt die vorgeschriebene Einrichtung während der Anmeldung.
func (s *AuthService) LoginTwoFactorSetup(ctx context.Context, token string) (*TwoFactorSetup, error) {
	challenge, err := s.twoFactor.repo.GetChallenge(ctx, hashToken(token))
	if err != nil {
		return nil, err
	}
	user, err := s.challengeUser(ctx, challenge, domain.ChallengeSetup)
	if err != nil {
		return nil, err
	}
	return s.twoFactor.Start(ctx, user)
}

// LoginTwoFactorEnable schließt die vorgeschriebene Einrichtung ab und meldet an.
func (s *AuthService) LoginTwoFactorEnable(ctx context.Context, token, code, ipAddress, userAgent string) (*LoginResult, error) {
	challenge, err := s.twoFactor.repo.ClaimChallenge(ctx, hashToken(token))
	if err != nil {
		return nil, err
	}
	user, err := s.challengeUser(ctx, challenge, domain.ChallengeSetup)
	if err != nil {
		return nil, err
	}
	codes, err := s.twoFactor.Enable(ctx, user, code, uuid.Nil, func() error { return s.finishChallenge(ctx, challenge) })
	if err != nil {
		return nil, err
	}
	result, err := s.completeLogin(ctx, user, ipAddress, userAgent, true)
	if err != nil {
		return nil, err
	}
	result.RecoveryCodes = codes
	return result, nil
}

// completeLogin stellt nach erfüllter Prüfung die Sitzung aus. Erst hier beginnt die
// Zählung der Fehlversuche neu, sonst könnte ein bekanntes Passwort sie zurücksetzen.
func (s *AuthService) completeLogin(ctx context.Context, user *domain.User, ipAddress, userAgent string, secondFactor bool) (*LoginResult, error) {
	if err := s.userRepo.ResetFailedLogins(ctx, user.ID); err != nil {
		s.logger.Error().Err(err).Msg("failed to reset failed logins")
	}
	if err := s.userRepo.UpdateLastLogin(ctx, user.ID); err != nil {
		s.logger.Error().Err(err).Msg("failed to update last login")
	}
	tokens, err := s.issueSession(ctx, user, ipAddress, userAgent, secondFactor)
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("user_id", user.ID.String()).Bool("second_factor", secondFactor).Msg("user logged in")
	return &LoginResult{Tokens: tokens, User: user}, nil
}

// currentSession liefert die laufende Sitzung. Ein Zugangstoken bleibt nach dem Ende der
// Sitzung noch Minuten gültig und darf dann keinen neuen Zugang mehr öffnen.
func (s *AuthService) currentSession(ctx context.Context, userID, sessionID uuid.UUID) (*domain.Session, error) {
	sessions, err := s.sessionRepo.ListActiveForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("session lookup failed: %w", err)
	}
	for _, session := range sessions {
		if session.ID == sessionID {
			return session, nil
		}
	}
	return nil, domain.ErrSessionUnknown
}

// qrAllowed prüft, ob ein angemeldeter Browser einen Scanner anmelden darf, und meldet,
// ob die neue Sitzung den zweiten Schritt erbt.
func (s *AuthService) qrAllowed(ctx context.Context, target *domain.User, requesterID, sessionID uuid.UUID) (bool, error) {
	state, err := s.twoFactorState(ctx, target)
	if err != nil {
		return false, err
	}
	if requesterID != target.ID && (state.Enabled || state.Mandatory) {
		return false, domain.ErrTwoFactorOwnQR
	}
	if state.Mandatory && !state.Enabled {
		return false, domain.ErrTwoFactorSetupFirst
	}
	if sessionID == uuid.Nil && !state.Enabled {
		return false, nil // Token aus einer Version ohne Sitzungskennung
	}
	session, err := s.currentSession(ctx, requesterID, sessionID)
	if err != nil {
		return false, err
	}
	if requesterID != target.ID {
		return false, nil
	}
	if state.Enabled && !session.SecondFactor {
		return false, domain.ErrSessionUnknown
	}
	return session.SecondFactor, nil
}
