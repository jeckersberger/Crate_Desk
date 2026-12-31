package application

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// SessionView is a session as shown to its owner.
type SessionView struct {
	*domain.Session
	Current bool `json:"current"`
}

// issueSession creates a stored session and its token pair for a verified user.
func (s *AuthService) issueSession(ctx context.Context, user *domain.User, ipAddress, userAgent string, secondFactor bool) (*TokenPair, error) {
	sessionID := uuid.New()
	accessToken, expiresAt, err := s.generateAccessToken(user, sessionID)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to generate access token")
		return nil, fmt.Errorf("token generation failed: %w", err)
	}
	refreshToken, err := generateRefreshToken()
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to generate refresh token")
		return nil, fmt.Errorf("refresh token generation failed: %w", err)
	}

	now := time.Now()
	session := &domain.Session{
		ID:           sessionID,
		UserID:       user.ID,
		TenantID:     user.TenantID,
		TokenHash:    hashToken(refreshToken),
		IPAddress:    peerIP(ipAddress),
		UserAgent:    truncate(strings.ToValidUTF8(userAgent, ""), 500),
		LastActivity: now,
		IsActive:     true,
		ExpiresAt:    now.Add(s.refreshExpiry),
		CreatedAt:    now,
		SecondFactor: secondFactor,
	}
	if err := s.sessionRepo.Create(ctx, session); err != nil {
		s.logger.Error().Err(err).Msg("failed to create session")
		return nil, fmt.Errorf("session creation failed: %w", err)
	}
	return &TokenPair{AccessToken: accessToken, RefreshToken: refreshToken, ExpiresAt: expiresAt}, nil
}

// ListSessions returns the user's active sessions and marks the current one.
func (s *AuthService) ListSessions(ctx context.Context, userID, current uuid.UUID) ([]SessionView, error) {
	sessions, err := s.sessionRepo.ListActiveForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing sessions failed: %w", err)
	}
	views := make([]SessionView, 0, len(sessions))
	for _, session := range sessions {
		views = append(views, SessionView{Session: session, Current: session.ID == current})
	}
	return views, nil
}

// RevokeSession ends one session of the user.
func (s *AuthService) RevokeSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	found, err := s.sessionRepo.DeactivateForUser(ctx, userID, sessionID)
	if err != nil {
		return fmt.Errorf("session revocation failed: %w", err)
	}
	if !found {
		return domain.ErrSessionNotFound
	}
	return nil
}

// RevokeOtherSessions ends every session of the user except the current one.
func (s *AuthService) RevokeOtherSessions(ctx context.Context, userID, current uuid.UUID) (int64, error) {
	if current == uuid.Nil {
		return 0, domain.ErrSessionUnknown
	}
	count, err := s.sessionRepo.DeactivateOthers(ctx, userID, current)
	if err != nil {
		return 0, fmt.Errorf("session revocation failed: %w", err)
	}
	return count, nil
}

// tokenIDForSession binds an access token to its session through the standard
// jti claim. The random suffix keeps every token ID unique.
func tokenIDForSession(sessionID uuid.UUID) string {
	return sessionID.String() + ":" + uuid.NewString()
}

// SessionIDFromClaims returns the session an access token was issued for, or
// uuid.Nil for tokens issued before sessions were recorded in the token.
func SessionIDFromClaims(claims *middleware.Claims) uuid.UUID {
	if claims == nil {
		return uuid.Nil
	}
	raw, _, found := strings.Cut(claims.ID, ":")
	if !found {
		return uuid.Nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil
	}
	return id
}

// peerIP drops the port of a connection address so it fits the stored column.
func peerIP(address string) string {
	if host, _, err := net.SplitHostPort(address); err == nil {
		return truncate(host, 45)
	}
	return truncate(address, 45)
}
