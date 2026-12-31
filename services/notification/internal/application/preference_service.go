package application

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type UpdatePreferenceRequest struct {
	Channel string `json:"channel"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
}

type PreferenceService struct {
	repo   domain.NotificationPreferenceRepository
	logger zerolog.Logger
}

func NewPreferenceService(repo domain.NotificationPreferenceRepository, logger zerolog.Logger) *PreferenceService {
	return &PreferenceService{
		repo:   repo,
		logger: logger.With().Str("service", "preference").Logger(),
	}
}

// ListFor nennt nur, was für die Rolle vorgesehen ist.
func (s *PreferenceService) ListFor(ctx context.Context, tenantID, userID uuid.UUID, role string) ([]*domain.NotificationPreference, error) {
	all, err := s.List(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}
	off, err := s.repo.CompanyOff(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	visible := make([]*domain.NotificationPreference, 0, len(all))
	for _, pref := range all {
		if option, ok := domain.OptionFor(pref.Type, pref.Channel); ok && option.For(role) {
			pref.CompanyOff = slices.Contains(off, pref.Type)
			visible = append(visible, pref)
		}
	}
	return visible, nil
}

// Company nennt alle Arten, die eine Firma für alle abschalten kann.
func (s *PreferenceService) Company(ctx context.Context, tenantID uuid.UUID) ([]domain.CompanyPreference, error) {
	off, err := s.repo.CompanyOff(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	result := []domain.CompanyPreference{}
	for _, option := range domain.PreferenceCatalog {
		if option.Company {
			result = append(result, domain.CompanyPreference{Type: option.Type, Enabled: !slices.Contains(off, option.Type)})
		}
	}
	return result, nil
}

func (s *PreferenceService) UpdateCompany(ctx context.Context, tenantID, actorID uuid.UUID, pref domain.CompanyPreference) error {
	if option, ok := domain.OptionFor(pref.Type, domain.ChannelInApp); !ok || !option.Company {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Diese Benachrichtigung kann nicht für die Firma geschaltet werden.")
	}
	return s.repo.SetCompany(ctx, tenantID, actorID, pref)
}

// Wanted streicht alle, die eine Art abgeschaltet haben, selbst oder als Firma.
func (s *PreferenceService) Wanted(ctx context.Context, tenantID uuid.UUID, prefType string, users []uuid.UUID) ([]uuid.UUID, error) {
	off, err := s.repo.CompanyOff(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if slices.Contains(off, prefType) {
		return nil, nil
	}
	without, err := s.repo.Unsubscribed(ctx, tenantID, prefType, domain.ChannelInApp)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(users), func(id uuid.UUID) bool { return slices.Contains(without, id) }), nil
}

// List returns one entry per available option: the stored choice or its default.
func (s *PreferenceService) List(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) ([]*domain.NotificationPreference, error) {
	stored, err := s.repo.List(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}
	result := make([]*domain.NotificationPreference, 0, len(domain.PreferenceCatalog))
	for _, option := range domain.PreferenceCatalog {
		effective := &domain.NotificationPreference{TenantID: tenantID, UserID: userID, Type: option.Type, Channel: option.Channel, Enabled: option.Default}
		for _, pref := range stored {
			if pref.Type == option.Type && pref.Channel == option.Channel {
				effective = pref
			}
		}
		result = append(result, effective)
	}
	return result, nil
}

// Update stores one switch. The e-mail channel always uses the address of the
// signed-in user, so nobody can direct notifications to foreign addresses.
func (s *PreferenceService) Update(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, email, role string, req UpdatePreferenceRequest) (*domain.NotificationPreference, error) {
	if option, ok := domain.OptionFor(req.Type, req.Channel); !ok || !option.For(role) {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Unbekannte Benachrichtigung oder unbekannter Kanal")
	}
	pref := &domain.NotificationPreference{
		ID:       uuid.New(),
		TenantID: tenantID,
		UserID:   userID,
		Channel:  req.Channel,
		Type:     req.Type,
		Enabled:  req.Enabled,
	}
	if req.Channel == domain.ChannelEmail && req.Enabled {
		if !maildelivery.ValidAddress(email) {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Für Ihr Benutzerkonto ist keine gültige E-Mail-Adresse hinterlegt")
		}
		pref.RecipientEmail = email
	}
	if err := s.repo.Upsert(ctx, pref); err != nil {
		return nil, err
	}
	s.logger.Info().Str("channel", pref.Channel).Str("type", pref.Type).Bool("enabled", pref.Enabled).Msg("preference updated")
	return pref, nil
}

// SubscribedUsers lists users who explicitly enabled an option that is off by default.
func (s *PreferenceService) SubscribedUsers(ctx context.Context, tenantID uuid.UUID, prefType, channel string) ([]uuid.UUID, error) {
	prefs, err := s.repo.EnabledFor(ctx, tenantID, prefType, channel)
	if err != nil {
		return nil, err
	}
	users := make([]uuid.UUID, 0, len(prefs))
	for _, pref := range prefs {
		users = append(users, pref.UserID)
	}
	return users, nil
}
