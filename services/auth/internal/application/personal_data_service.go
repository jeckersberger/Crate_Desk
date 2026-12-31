package application

import (
	"context"
	"crypto/rand"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

// PersonalDataService gibt Auskunft über Benutzer und anonymisiert ausgeschiedene.
type PersonalDataService struct {
	users  domain.UserRepository
	store  domain.UserPersonalDataRepository
	others []domain.PersonalDataService
	logger zerolog.Logger
}

func NewPersonalDataService(users domain.UserRepository, store domain.UserPersonalDataRepository, logger zerolog.Logger, others ...domain.PersonalDataService) *PersonalDataService {
	return &PersonalDataService{users: users, store: store, others: others, logger: logger.With().Str("service", "personal_data").Logger()}
}

// PersonalDataRequest nennt den Benutzer und die handelnde Person mit ihrem Anmeldenachweis.
type PersonalDataRequest struct {
	TenantID, UserID, ActorID uuid.UUID
	Authorization             string
}

func (s *PersonalDataService) Disclose(ctx context.Context, req PersonalDataRequest) (*domain.UserDisclosure, error) {
	user, err := s.users.GetByIDAndTenant(ctx, req.UserID, req.TenantID)
	if err != nil {
		return nil, domain.ErrUserNotFound
	}
	return s.store.Disclose(ctx, user)
}

// confirmName ist der Name, den die Oberfläche zum Eintippen vorgibt.
func confirmName(user *domain.User) string {
	if name := user.FullName(); name != "" {
		return name
	}
	return user.Email
}

func (s *PersonalDataService) overview(ctx context.Context, req PersonalDataRequest) (*domain.User, *personaldata.Overview, error) {
	if req.UserID == req.ActorID {
		return nil, nil, domain.ErrSelfAnonymize
	}
	user, err := s.users.GetByIDAndTenant(ctx, req.UserID, req.TenantID)
	switch {
	case err != nil:
		return nil, nil, domain.ErrUserNotFound
	case user.AnonymizedAt != nil:
		return nil, nil, domain.ErrUserAnonymized
	case user.IsActive:
		return nil, nil, domain.ErrUserActive
	}
	result := &personaldata.Overview{Removes: []string{
		"Benutzerkonto: Name, Benutzername, E-Mail, Telefon, Bild und Passwort",
		"Sitzungen mit IP-Adressen und Geräten, Anmeldung in zwei Schritten, Einladungen",
	}}
	for _, other := range s.others {
		part, err := other.Preview(ctx, req.Authorization, personaldata.Subject{UserID: &req.UserID})
		if err != nil {
			return nil, nil, err
		}
		result.Add(part)
	}
	result.Keeps = append(result.Keeps,
		"Das Änderungsprotokoll mit der Benutzernummer und IP-Adresse, damit Vorgänge nachvollziehbar bleiben",
		"Rechnungen, Buchungen, Unterschriften und Prüfnachweise, auch wenn dort der Name steht: Sie bleiben wegen der gesetzlichen Aufbewahrungspflicht unverändert",
		"Dokumente, bereits verschickte Nachrichten und Datensicherungen, bis sie überschrieben werden",
	)
	return user, result.Normalize(), nil
}

func (s *PersonalDataService) Preview(ctx context.Context, req PersonalDataRequest) (*personaldata.Overview, error) {
	_, result, err := s.overview(ctx, req)
	return result, err
}

// Anonymize entfernt zuerst die Angaben in anderen Diensten. Bricht der Vorgang ab,
// steht das Konto noch und derselbe Aufruf führt ihn zu Ende.
func (s *PersonalDataService) Anonymize(ctx context.Context, req PersonalDataRequest, confirm string) error {
	user, overview, err := s.overview(ctx, req)
	if err != nil {
		return err
	}
	if !personaldata.SameName(confirm, confirmName(user)) {
		return personaldata.ErrNameMismatch
	}
	if len(overview.Open) > 0 {
		return personaldata.ErrOpenItems
	}
	// Ein Passwort, das niemand kennt: Das Konto lässt sich nie wieder benutzen.
	hash, err := HashPassword(rand.Text())
	if err != nil {
		return err
	}
	for _, other := range s.others {
		if err := other.Anonymize(ctx, req.Authorization, personaldata.Subject{UserID: &req.UserID}); err != nil {
			return err
		}
	}
	if err := s.store.Anonymize(ctx, req.TenantID, req.UserID, hash); err != nil {
		return err
	}
	s.logger.Info().Str("user_id", req.UserID.String()).Msg("user anonymized")
	return nil
}
