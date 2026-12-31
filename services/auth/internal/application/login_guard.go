package application

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/auditlog"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// knownAddressPeriod limits how long an earlier sign-in vouches for an address.
const knownAddressPeriod = 30 * 24 * time.Hour

// knownAddress reports whether the user recently signed in from this address.
// A lock caused by strangers then does not shut the user out; the quota per
// address still applies. Internal addresses may stand for anybody behind a
// tunnel and therefore never vouch for a user.
func (s *AuthService) knownAddress(ctx context.Context, userID uuid.UUID, address string) bool {
	address = peerIP(address)
	if middleware.SharedAddress(address) {
		return false
	}
	known, err := s.sessionRepo.KnownAddress(ctx, userID, address, time.Now().Add(-knownAddressPeriod))
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to check earlier sign-ins")
		return false
	}
	return known
}

// recordLock adds the lock to the company's log. The token is only passed to
// the audit service, which needs to know the company.
func (s *AuthService) recordLock(user *domain.User) {
	recorder := auditlog.Default()
	if recorder == nil {
		return
	}
	token, _, err := s.generateAccessToken(user, uuid.New())
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to record account lock")
		return
	}
	recorder.Record(token, auditlog.Event{Action: auditlog.ActionExecute, EntityType: "session", Step: "account-locked"})
}

// CommandToken lets a command on the server write one entry into the company's log.
func (s *AuthService) CommandToken(user *domain.User) (string, error) {
	token, _, err := s.signAccessToken(user, "server-command", time.Minute)
	return token, err
}

// unknownUserHash is a hash no password belongs to.
var unknownUserHash = sync.OnceValue(func() string {
	hash, err := HashPassword(uuid.NewString())
	if err != nil {
		return ""
	}
	return hash
})
