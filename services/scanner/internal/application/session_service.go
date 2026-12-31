package application

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// ---------------------------------------------------------------------------
// Request / Response DTOs
// ---------------------------------------------------------------------------

// CreateSessionRequest holds the data for creating a scan session.
type CreateSessionRequest struct {
	SessionType string     `json:"session_type"`
	ProjectID   *uuid.UUID `json:"project_id,omitempty"`
}

// SignatureRequest holds the base64-encoded signature data.
type SignatureRequest struct {
	SignatureData string `json:"signature_data"`
}

// ResolveResult is the response from resolving an equipment identifier.
type ResolveResult struct {
	Found     bool        `json:"found"`
	Equipment interface{} `json:"equipment,omitempty"`
	Source    string      `json:"source,omitempty"`
}

// SessionProtocol holds a session with all its events.
type SessionProtocol = domain.SessionProtocol

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// SessionService implements the application-level use cases for scan sessions.
type SessionService struct {
	sessionRepo      domain.ScanSessionRepository
	logger           zerolog.Logger
	inventoryBaseURL string
}

// NewSessionService constructs a new SessionService.
func NewSessionService(
	sessionRepo domain.ScanSessionRepository,
	logger zerolog.Logger,
	inventoryBaseURL string,
) *SessionService {
	return &SessionService{
		sessionRepo:      sessionRepo,
		logger:           logger.With().Str("service", "session").Logger(),
		inventoryBaseURL: inventoryBaseURL,
	}
}

// CreateSession creates a new scan session.
func (s *SessionService) CreateSession(
	ctx context.Context,
	tenantID uuid.UUID,
	userID uuid.UUID,
	req CreateSessionRequest,
) (*domain.ScanSession, error) {
	if req.SessionType == "" {
		req.SessionType = domain.SessionTypeCheckout
	}
	if !domain.ValidSessionType(req.SessionType) {
		return nil, domain.ErrInvalidSessionType
	}

	now := time.Now()
	session := &domain.ScanSession{
		ID:          uuid.New(),
		TenantID:    tenantID,
		SessionType: req.SessionType,
		ProjectID:   req.ProjectID,
		StartedBy:   userID,
		StartedAt:   now,
		ItemsCount:  0,
		Status:      domain.SessionStatusActive,
	}

	if err := s.sessionRepo.Create(ctx, session); err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to create scan session")
		return nil, fmt.Errorf("create session: %w", err)
	}

	s.logger.Info().
		Str("session_id", session.ID.String()).
		Str("tenant_id", tenantID.String()).
		Str("type", req.SessionType).
		Msg("scan session created")

	return session, nil
}

// EndSession marks a session as completed.
func (s *SessionService) EndSession(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) (*domain.ScanSession, error) {
	if err := s.sessionRepo.End(ctx, id, tenantID); err != nil {
		s.logger.Error().Err(err).
			Str("session_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to end scan session")
		return nil, fmt.Errorf("end session: %w", err)
	}

	session, err := s.sessionRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("end session – fetch: %w", err)
	}

	s.logger.Info().
		Str("session_id", id.String()).
		Str("tenant_id", tenantID.String()).
		Int("items_count", session.ItemsCount).
		Msg("scan session ended")

	return session, nil
}

// GetProtocol returns a session with all its scan events.
func (s *SessionService) GetProtocol(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) (*SessionProtocol, error) {
	if repo, ok := s.sessionRepo.(domain.ProtocolRepository); ok {
		return repo.Protocol(ctx, tenantID, id)
	}
	session, err := s.sessionRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("session_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to get session for protocol")
		return nil, fmt.Errorf("get protocol – session: %w", err)
	}

	events, err := s.sessionRepo.GetSessionEvents(ctx, id, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("session_id", id.String()).
			Msg("failed to get session events")
		return nil, fmt.Errorf("get protocol – events: %w", err)
	}

	return &SessionProtocol{
		Session: session,
		Events:  events,
		Photos:  []domain.Photo{},
	}, nil
}

// SaveSignature saves a base64 signature to a session.
func (s *SessionService) SaveSignature(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
	req SignatureRequest,
) error {
	if _, err := domain.ValidateSignature(req.SignatureData); err != nil {
		return err
	}

	if err := s.sessionRepo.UpdateSignature(ctx, id, tenantID, req.SignatureData); err != nil {
		s.logger.Error().Err(err).
			Str("session_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to save signature")
		return fmt.Errorf("save signature: %w", err)
	}

	s.logger.Info().
		Str("session_id", id.String()).
		Str("tenant_id", tenantID.String()).
		Msg("signature saved")

	return nil
}

func (s *SessionService) AuthorizeSession(ctx context.Context, id, tenant, actor uuid.UUID) error {
	session, err := s.sessionRepo.GetByID(ctx, id, tenant)
	if err != nil {
		return err
	}
	if actor == uuid.Nil || session.StartedBy != actor {
		return apperrors.ErrForbidden
	}
	return nil
}
func (s *SessionService) Finalize(ctx context.Context, tenant, actor, id uuid.UUID, c domain.FinalizeSession) (*domain.SessionProtocol, bool, error) {
	repo, ok := s.sessionRepo.(domain.ProtocolRepository)
	if !ok {
		return nil, false, apperrors.ErrInternal
	}
	return repo.Finalize(ctx, tenant, actor, id, c)
}
func (s *SessionService) ListSessions(ctx context.Context, tenant uuid.UUID, f domain.SessionFilter) ([]domain.SessionSummary, int64, error) {
	repo, ok := s.sessionRepo.(domain.ProtocolRepository)
	if !ok {
		return nil, 0, apperrors.ErrInternal
	}
	return repo.ListSessions(ctx, tenant, f)
}
