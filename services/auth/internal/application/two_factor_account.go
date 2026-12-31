package application

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// TwoFactorView ist der Stand im eigenen Profil.
type TwoFactorView struct {
	Enabled       bool       `json:"enabled"`
	EnabledAt     *time.Time `json:"enabled_at"`
	Mandatory     bool       `json:"mandatory"`
	RecoveryCodes int        `json:"recovery_codes_left"`
}

func (s *AuthService) TwoFactorView(ctx context.Context, tenantID, userID uuid.UUID) (*TwoFactorView, error) {
	user, err := s.userRepo.GetByIDAndTenant(ctx, userID, tenantID)
	if err != nil {
		return nil, domain.ErrUserNotFound
	}
	state, err := s.twoFactorState(ctx, user)
	if err != nil {
		return nil, err
	}
	return &TwoFactorView{Enabled: state.Enabled, EnabledAt: state.EnabledAt, Mandatory: state.Mandatory, RecoveryCodes: state.RecoveryCodes}, nil
}

// signedIn lädt das eigene Konto und verlangt eine Sitzung, die noch läuft.
func (s *AuthService) signedIn(ctx context.Context, tenantID, userID, sessionID uuid.UUID) (*domain.User, error) {
	user, err := s.userRepo.GetByIDAndTenant(ctx, userID, tenantID)
	if err != nil || !user.IsActive {
		return nil, domain.ErrUserNotFound
	}
	if _, err := s.currentSession(ctx, userID, sessionID); err != nil {
		return nil, err
	}
	return user, nil
}

// StartTwoFactor beginnt die Einrichtung im Profil nach Bestätigung mit dem Passwort.
func (s *AuthService) StartTwoFactor(ctx context.Context, tenantID, userID, sessionID uuid.UUID, password string) (*TwoFactorSetup, error) {
	user, err := s.signedIn(ctx, tenantID, userID, sessionID)
	if err != nil {
		return nil, err
	}
	if !VerifyPassword(user.PasswordHash, password) {
		return nil, domain.ErrOldPasswordWrong
	}
	return s.twoFactor.Start(ctx, user)
}

// EnableTwoFactor schaltet nach gültigem Code ein und beendet alle anderen Sitzungen.
func (s *AuthService) EnableTwoFactor(ctx context.Context, tenantID, userID, sessionID uuid.UUID, code string) ([]string, error) {
	user, err := s.signedIn(ctx, tenantID, userID, sessionID)
	if err != nil {
		return nil, err
	}
	return s.twoFactor.Enable(ctx, user, code, sessionID, nil)
}

// confirmTwoFactor verlangt Passwort und Code, bevor sich am zweiten Schritt etwas ändert.
func (s *AuthService) confirmTwoFactor(ctx context.Context, tenantID, userID, sessionID uuid.UUID, password, code string) (*domain.User, error) {
	user, err := s.signedIn(ctx, tenantID, userID, sessionID)
	if err != nil {
		return nil, err
	}
	state, err := s.twoFactorState(ctx, user)
	if err != nil {
		return nil, err
	}
	if !state.Enabled {
		return nil, domain.ErrTwoFactorInactive
	}
	if !VerifyPassword(user.PasswordHash, password) {
		return nil, domain.ErrOldPasswordWrong
	}
	return user, s.twoFactor.Check(ctx, user, code, true)
}

// DisableTwoFactor schaltet den zweiten Schritt aus, solange die Firma ihn nicht vorschreibt.
func (s *AuthService) DisableTwoFactor(ctx context.Context, tenantID, userID, sessionID uuid.UUID, password, code string) error {
	user, err := s.signedIn(ctx, tenantID, userID, sessionID)
	if err != nil {
		return err
	}
	if state, err := s.twoFactorState(ctx, user); err != nil {
		return err
	} else if state.Mandatory {
		return domain.ErrTwoFactorMandatory
	}
	if _, err := s.confirmTwoFactor(ctx, tenantID, userID, sessionID, password, code); err != nil {
		return err
	}
	if _, err := s.twoFactor.repo.Remove(ctx, tenantID, userID, sessionID); err != nil {
		return err
	}
	s.logger.Info().Str("user_id", userID.String()).Msg("two factor sign-in disabled")
	return nil
}

// RenewRecoveryCodes ersetzt die Wiederherstellungscodes und beendet alle anderen Sitzungen.
func (s *AuthService) RenewRecoveryCodes(ctx context.Context, tenantID, userID, sessionID uuid.UUID, password, code string) ([]string, error) {
	user, err := s.confirmTwoFactor(ctx, tenantID, userID, sessionID, password, code)
	if err != nil {
		return nil, err
	}
	return s.twoFactor.ReplaceCodes(ctx, user, sessionID)
}

// ResetTwoFactor hilft einer anderen Person, deren Handy verloren ist. Der Administrator
// bestätigt mit dem eigenen Passwort; alle Sitzungen der Person enden.
func (s *AuthService) ResetTwoFactor(ctx context.Context, tenantID, adminID, sessionID, targetID uuid.UUID, password string) error {
	if adminID == targetID {
		return domain.ErrTwoFactorSelfReset
	}
	admin, err := s.signedIn(ctx, tenantID, adminID, sessionID)
	if err != nil {
		return err
	}
	if admin.Role != domain.RoleAdmin {
		return domain.ErrInsufficientRole
	}
	if !VerifyPassword(admin.PasswordHash, password) {
		return domain.ErrOldPasswordWrong
	}
	if _, err := s.userRepo.GetByIDAndTenant(ctx, targetID, tenantID); err != nil {
		return domain.ErrUserNotFound
	}
	removed, err := s.twoFactor.repo.Remove(ctx, tenantID, targetID, uuid.Nil)
	if err != nil {
		return err
	}
	if !removed {
		return domain.ErrTwoFactorInactive
	}
	s.logger.Warn().Str("user_id", targetID.String()).Str("admin_id", adminID.String()).Msg("two factor sign-in reset by administrator")
	return nil
}

func (s *AuthService) TwoFactorMandatory(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	return s.twoFactor.repo.Mandatory(ctx, tenantID)
}

func (s *AuthService) SetTwoFactorMandatory(ctx context.Context, tenantID uuid.UUID, mandatory bool) error {
	return s.twoFactor.repo.SetMandatory(ctx, tenantID, mandatory)
}

func (s *AuthService) TwoFactorUsers(ctx context.Context, tenantID uuid.UUID) ([]uuid.UUID, error) {
	return s.twoFactor.repo.EnabledUsers(ctx, tenantID)
}
