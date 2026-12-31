package application

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// Argon2id parameters.
const (
	argon2Time    = 1
	argon2Memory  = 64 * 1024
	argon2Threads = 4
	argon2KeyLen  = 32
	argon2SaltLen = 16
)

// TokenPair holds access and refresh tokens returned after authentication.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"`
}

// LoginRequest represents a login attempt.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	// TwoFactor: Das Programm beherrscht den zweiten Schritt. Sonst gibt es nur einen Hinweis.
	TwoFactor bool `json:"two_factor"`
}

// RefreshRequest carries a refresh token for token rotation.
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// ChangePasswordRequest carries old and new passwords.
type ChangePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// AuthService orchestrates authentication and token lifecycle.
type AuthService struct {
	userRepo      domain.UserRepository
	sessionRepo   domain.SessionRepository
	qrLoginRepo   domain.QRLoginRepository
	resetRepo     domain.PasswordResetRepository
	recovery      *RecoveryService
	twoFactor     *TwoFactorService
	privateKey    *rsa.PrivateKey
	publicKey     *rsa.PublicKey
	accessExpiry  time.Duration
	refreshExpiry time.Duration
	logger        zerolog.Logger
}

// NewAuthService creates a new AuthService with all dependencies.
func NewAuthService(
	userRepo domain.UserRepository,
	sessionRepo domain.SessionRepository,
	qrLoginRepo domain.QRLoginRepository,
	resetRepo domain.PasswordResetRepository,
	privateKey *rsa.PrivateKey,
	publicKey *rsa.PublicKey,
	accessExpiry time.Duration,
	refreshExpiry time.Duration,
	logger zerolog.Logger,
) *AuthService {
	if accessExpiry == 0 {
		accessExpiry = 1 * time.Hour
	}
	if refreshExpiry == 0 {
		refreshExpiry = 30 * 24 * time.Hour
	}
	return &AuthService{
		userRepo:      userRepo,
		sessionRepo:   sessionRepo,
		qrLoginRepo:   qrLoginRepo,
		resetRepo:     resetRepo,
		privateKey:    privateKey,
		publicKey:     publicKey,
		accessExpiry:  accessExpiry,
		refreshExpiry: refreshExpiry,
		logger:        logger,
	}
}

// Login checks the password. Tokens are only returned when no second step applies;
// that an account has one becomes visible with the right password only.
func (s *AuthService) Login(
	ctx context.Context,
	tenantID uuid.UUID,
	req LoginRequest,
	ipAddress, userAgent string,
) (*LoginResult, error) {
	user, err := s.userRepo.GetByEmail(ctx, tenantID, req.Email)
	if err != nil {
		// Same effort as for an existing account, so the response time reveals nothing.
		VerifyPassword(unknownUserHash(), req.Password)
		s.logger.Warn().Msg("user not found during login")
		return nil, domain.ErrInvalidCredentials
	}

	if user.IsLocked() && !s.knownAddress(ctx, user.ID, ipAddress) {
		s.logger.Warn().Str("user_id", user.ID.String()).Msg("login attempt on locked account")
		return nil, domain.ErrAccountLocked
	}

	if !VerifyPassword(user.PasswordHash, req.Password) {
		s.countFailedLogin(ctx, user)
		return nil, domain.ErrInvalidCredentials
	}

	// Only somebody who knows the password learns that the account is disabled.
	if !user.IsActive {
		s.logger.Warn().Str("user_id", user.ID.String()).Msg("login attempt on disabled account")
		return nil, domain.ErrAccountDisabled
	}

	challenge, err := s.secondStep(ctx, user, req.TwoFactor)
	if err != nil {
		return nil, err
	}
	if challenge != nil {
		return &LoginResult{Challenge: challenge}, nil
	}
	return s.completeLogin(ctx, user, ipAddress, userAgent, false)
}

// Refresh rotates the refresh token and issues a new access token.
func (s *AuthService) Refresh(ctx context.Context, req RefreshRequest) (*TokenPair, error) {
	tokenHash := hashToken(req.RefreshToken)

	session, err := s.sessionRepo.GetByTokenHash(ctx, tokenHash)
	if err != nil || session == nil || !session.IsActive || time.Now().After(session.ExpiresAt) {
		return nil, domain.ErrSessionExpired
	}

	user, err := s.userRepo.GetByID(ctx, session.UserID)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to get user for token refresh")
		return nil, domain.ErrSessionExpired
	}
	// A disabled account must not extend its access with an old refresh token.
	if !user.IsActive {
		if err := s.sessionRepo.DeactivateAllForUser(ctx, user.ID); err != nil {
			s.logger.Error().Err(err).Msg("failed to end sessions of disabled account")
		}
		return nil, domain.ErrSessionExpired
	}
	// Whatever way a session was opened: without the second step it ends once the account has one.
	if state, err := s.twoFactorState(ctx, user); err != nil {
		return nil, err
	} else if state.Enabled && !session.SecondFactor {
		return nil, domain.ErrSessionExpired
	}

	accessToken, expiresAt, err := s.generateAccessToken(user, session.ID)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to generate access token on refresh")
		return nil, fmt.Errorf("token generation failed: %w", err)
	}

	newRefreshToken, err := generateRefreshToken()
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to generate new refresh token")
		return nil, fmt.Errorf("refresh token generation failed: %w", err)
	}

	// Compare-and-set: a refresh token can be exchanged exactly once, and a
	// session revoked in the meantime is not revived.
	rotated, err := s.sessionRepo.RotateTokenHash(ctx, session.ID, tokenHash, hashToken(newRefreshToken))
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to update session token hash")
		return nil, fmt.Errorf("session update failed: %w", err)
	}
	if !rotated {
		return nil, domain.ErrSessionExpired
	}

	s.logger.Info().Str("user_id", session.UserID.String()).Msg("token refreshed")

	return &TokenPair{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		ExpiresAt:    expiresAt,
	}, nil
}

// Logout deactivates the session associated with the given refresh token.
func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	tokenHash := hashToken(refreshToken)

	session, err := s.sessionRepo.GetByTokenHash(ctx, tokenHash)
	if err != nil || session == nil {
		return nil // idempotent — already gone
	}

	if err := s.sessionRepo.Deactivate(ctx, session.ID); err != nil {
		s.logger.Error().Err(err).Msg("failed to deactivate session")
		return fmt.Errorf("logout failed: %w", err)
	}

	s.logger.Info().Str("session_id", session.ID.String()).Msg("session deactivated")
	return nil
}

// ChangePassword verifies the old password, stores the new one and ends every
// other session of the user. The session that made the change stays signed in;
// without a known current session all sessions are ended.
func (s *AuthService) ChangePassword(ctx context.Context, userID, currentSession uuid.UUID, req ChangePasswordRequest) error {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		s.logger.Error().Err(err).Msg("user not found for password change")
		return domain.ErrUserNotFound
	}

	if !VerifyPassword(user.PasswordHash, req.OldPassword) {
		return domain.ErrOldPasswordWrong
	}

	if err := validatePassword(req.NewPassword); err != nil {
		return err
	}

	newHash, err := HashPassword(req.NewPassword)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to hash new password")
		return fmt.Errorf("password hashing failed: %w", err)
	}

	if err := s.userRepo.UpdatePassword(ctx, userID, newHash); err != nil {
		s.logger.Error().Err(err).Msg("failed to update password")
		return fmt.Errorf("password update failed: %w", err)
	}

	if _, err := s.sessionRepo.DeactivateOthers(ctx, userID, currentSession); err != nil {
		s.logger.Error().Err(err).Msg("failed to deactivate sessions after password change")
		return fmt.Errorf("session revocation failed: %w", err)
	}

	s.logger.Info().Str("user_id", userID.String()).Msg("password changed, other sessions invalidated")
	return nil
}

// ValidateToken parses and validates a JWT, returning the embedded claims.
func (s *AuthService) ValidateToken(ctx context.Context, tokenString string) (*middleware.Claims, error) {
	claims, err := middleware.ParseAccessToken(tokenString, s.publicKey)
	if err != nil {
		return nil, domain.ErrInvalidToken
	}
	return claims, nil
}

// GenerateQRToken creates a one-time QR login token for the given user, requested by
// a signed-in account. The token is valid for 5 minutes and can be exchanged once for JWTs.
func (s *AuthService) GenerateQRToken(ctx context.Context, tenantID, userID, requesterID, sessionID uuid.UUID) (*domain.QRLoginToken, error) {
	// Verify the target user exists and is active.
	user, err := s.userRepo.GetByIDAndTenant(ctx, userID, tenantID)
	if err != nil {
		s.logger.Error().Err(err).Str("user_id", userID.String()).Msg("user not found for QR token generation")
		return nil, domain.ErrUserNotFound
	}
	if !user.IsActive {
		return nil, domain.ErrAccountDisabled
	}
	secondFactor, err := s.qrAllowed(ctx, user, requesterID, sessionID)
	if err != nil {
		return nil, err
	}

	// Generate a random 32-byte hex token (64 chars).
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		s.logger.Error().Err(err).Msg("failed to generate QR token")
		return nil, fmt.Errorf("QR token generation failed: %w", err)
	}
	token := hex.EncodeToString(tokenBytes)

	qrToken := &domain.QRLoginToken{
		ID:        uuid.New(),
		TenantID:  tenantID,
		UserID:    userID,
		Token:     token,
		ExpiresAt: time.Now().Add(5 * time.Minute),
		Used:      false,

		SessionID:    sessionID,
		SecondFactor: secondFactor,
	}

	if err := s.qrLoginRepo.Create(ctx, qrToken); err != nil {
		s.logger.Error().Err(err).Msg("failed to store QR login token")
		return nil, fmt.Errorf("QR token storage failed: %w", err)
	}

	s.logger.Info().
		Str("user_id", userID.String()).
		Str("token_id", qrToken.ID.String()).
		Msg("QR login token generated")

	return qrToken, nil
}

// QRTokenStatus returns the state of a token only to the account that created
// it. The raw token itself is never returned by the status response.
func (s *AuthService) QRTokenStatus(ctx context.Context, tenantID, userID uuid.UUID, token string) (string, error) {
	if strings.TrimSpace(token) == "" {
		return "", domain.ErrQRTokenInvalid
	}
	qrToken, err := s.qrLoginRepo.GetAnyByToken(ctx, token)
	if err != nil || qrToken.TenantID != tenantID || qrToken.UserID != userID {
		return "", domain.ErrQRTokenInvalid
	}
	if qrToken.Used {
		return "redeemed", nil
	}
	if !qrToken.ExpiresAt.After(time.Now()) {
		return "expired", nil
	}
	return "pending", nil
}

// ValidateQRToken validates a one-time QR token, marks it as used,
// and returns a JWT token pair plus the associated user.
func (s *AuthService) ValidateQRToken(
	ctx context.Context,
	token string,
	ipAddress, userAgent string,
) (*TokenPair, *domain.User, error) {
	// Atomic: mark used + return in single UPDATE ... RETURNING (prevents TOCTOU race)
	qrToken, err := s.qrLoginRepo.ClaimToken(ctx, token)
	if err != nil {
		s.logger.Warn().Str("token", token[:min(8, len(token))]).Msg("QR token invalid, expired, or already used")
		return nil, nil, domain.ErrQRTokenInvalid
	}

	// Load the user.
	user, err := s.userRepo.GetByIDAndTenant(ctx, qrToken.UserID, qrToken.TenantID)
	if err != nil {
		s.logger.Error().Err(err).Msg("user not found for QR login")
		return nil, nil, domain.ErrUserNotFound
	}

	if !user.IsActive {
		return nil, nil, domain.ErrAccountDisabled
	}

	// A lock only stops password guessing; the one-time token comes from a signed-in session.
	// The second step may have been switched on after the code was created.
	state, err := s.twoFactorState(ctx, user)
	if err != nil {
		return nil, nil, err
	}
	if (state.Enabled || state.Mandatory) && !qrToken.SecondFactor {
		return nil, nil, domain.ErrQRTokenInvalid
	}

	// Update last login timestamp.
	if err := s.userRepo.UpdateLastLogin(ctx, user.ID); err != nil {
		s.logger.Error().Err(err).Msg("failed to update last login for QR login")
	}

	tokens, err := s.issueSession(ctx, user, ipAddress, userAgent, qrToken.SecondFactor)
	if err != nil {
		return nil, nil, err
	}

	s.logger.Info().
		Str("user_id", user.ID.String()).
		Str("token_id", qrToken.ID.String()).
		Msg("user logged in via QR token")

	return tokens, user, nil
}

// --- private helpers ---

func (s *AuthService) generateAccessToken(user *domain.User, sessionID uuid.UUID) (string, int64, error) {
	return s.signAccessToken(user, tokenIDForSession(sessionID), s.accessExpiry)
}

func (s *AuthService) signAccessToken(user *domain.User, tokenID string, expiry time.Duration) (string, int64, error) {
	now := time.Now()
	expiresAt := now.Add(expiry)

	claims := &middleware.Claims{
		UserID:   user.ID,
		TenantID: user.TenantID,
		Email:    user.Email,
		Role:     user.Role,
		Use:      middleware.TokenUse,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    middleware.TokenIssuer,
			Audience:  jwt.ClaimStrings{middleware.TokenAudience},
			Subject:   user.ID.String(),
			ID:        tokenID,
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := token.SignedString(s.privateKey)
	if err != nil {
		return "", 0, err
	}
	return signed, expiresAt.Unix(), nil
}

func generateRefreshToken() (string, error) {
	b := make([]byte, 64)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// countFailedLogin counts a wrong password or code and locks the account step by step.
func (s *AuthService) countFailedLogin(ctx context.Context, user *domain.User) {
	// Use the DB-returned count (atomic) instead of stale in-memory value
	count, err := s.userRepo.IncrementFailedLogins(ctx, user.ID)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to increment failed logins")
		count = user.FailedLogins + 1 // fallback to in-memory estimate
	}
	if s.applyBruteForceLock(ctx, user.ID, count) {
		s.recordLock(user)
	}
}

func (s *AuthService) applyBruteForceLock(ctx context.Context, userID uuid.UUID, count int) bool {
	var lockDuration time.Duration
	switch {
	case count >= 15:
		lockDuration = 30 * time.Minute
	case count >= 10:
		lockDuration = 5 * time.Minute
	case count >= 5:
		lockDuration = 1 * time.Minute
	default:
		return false
	}

	lockUntil := time.Now().Add(lockDuration)
	if err := s.userRepo.LockUntil(ctx, userID, lockUntil); err != nil {
		s.logger.Error().Err(err).
			Str("user_id", userID.String()).
			Int("failed_count", count).
			Msg("failed to apply brute-force lock")
		return false
	}
	s.logger.Warn().
		Str("user_id", userID.String()).
		Int("failed_count", count).
		Dur("lock_duration", lockDuration).
		Msg("brute-force lock applied")
	return true
}
