package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// AccountService verknüpft Crew-Mitglieder mit Benutzerkonten.
type AccountService struct {
	repo      domain.AccountRepository
	directory domain.AccountDirectory
	logger    zerolog.Logger
}

func NewAccountService(repo domain.AccountRepository, directory domain.AccountDirectory, logger zerolog.Logger) *AccountService {
	return &AccountService{repo: repo, directory: directory, logger: logger.With().Str("service", "crew-account").Logger()}
}

// Set verknüpft das Konto oder löst die Verknüpfung, wenn userID nil ist.
func (s *AccountService) Set(ctx context.Context, tenantID, memberID uuid.UUID, userID *uuid.UUID, actor domain.Actor, authorization string) (*domain.CrewMember, error) {
	if userID != nil {
		if err := s.directory.RequireActive(ctx, authorization, tenantID, *userID); err != nil {
			return nil, err
		}
	}
	member, err := s.repo.SetAccount(ctx, tenantID, memberID, userID, actor)
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("crew_member_id", memberID.String()).Str("tenant_id", tenantID.String()).
		Str("actor_id", actor.ID.String()).Bool("linked", userID != nil).Msg("crew member account set")
	return member, nil
}

// History liefert die Änderungen der Verknüpfung, neueste zuerst.
func (s *AccountService) History(ctx context.Context, tenantID, memberID uuid.UUID) ([]*domain.AccountEvent, error) {
	return s.repo.ListAccountEvents(ctx, tenantID, memberID)
}
