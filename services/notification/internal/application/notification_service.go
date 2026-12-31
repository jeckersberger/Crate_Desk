package application

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

type CreateNotificationRequest struct {
	UserID        uuid.UUID  `json:"user_id"`
	Type          string     `json:"type"`
	Title         string     `json:"title"`
	Message       string     `json:"message"`
	ReferenceID   *uuid.UUID `json:"reference_id"`
	ReferenceType string     `json:"reference_type"`
}

// validate keeps the limits of the database columns, so that a wrong request is
// answered as such instead of failing on insert.
func (r CreateNotificationRequest) validate() error {
	switch {
	case strings.TrimSpace(r.Title) == "" || utf8.RuneCountInString(r.Title) > 255:
		return apperrors.Wrap(apperrors.ErrBadRequest, "Der Titel ist erforderlich und darf höchstens 255 Zeichen lang sein.")
	case r.Type == "" || utf8.RuneCountInString(r.Type) > 100:
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die Art ist erforderlich und darf höchstens 100 Zeichen lang sein.")
	case r.UserID == uuid.Nil:
		return apperrors.Wrap(apperrors.ErrBadRequest, "Der Empfänger fehlt.")
	case utf8.RuneCountInString(r.Message) > 5000 || utf8.RuneCountInString(r.ReferenceType) > 50:
		return apperrors.Wrap(apperrors.ErrBadRequest, "Der Text oder der Bezug ist zu lang.")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

type NotificationService struct {
	repo       domain.NotificationRepository
	publish    func(tenantID, userID uuid.UUID, n *domain.Notification)
	logger     zerolog.Logger
}

// OnCreated registers a function that pushes stored notifications to open windows.
func (s *NotificationService) OnCreated(publish func(tenantID, userID uuid.UUID, n *domain.Notification)) {
	s.publish = publish
}

func NewNotificationService(repo domain.NotificationRepository, logger zerolog.Logger) *NotificationService {
	return &NotificationService{
		repo:   repo,
		logger: logger.With().Str("service", "notification").Logger(),
	}
}

func (s *NotificationService) Create(ctx context.Context, tenantID uuid.UUID, req CreateNotificationRequest) (*domain.Notification, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}

	n := &domain.Notification{
		ID:            uuid.New(),
		TenantID:      tenantID,
		UserID:        req.UserID,
		Type:          req.Type,
		Title:         req.Title,
		Message:       req.Message,
		ReferenceID:   req.ReferenceID,
		ReferenceType: req.ReferenceType,
	}

	if err := s.repo.Create(ctx, n); err != nil {
		return nil, fmt.Errorf("create notification: %w", err)
	}

	if s.publish != nil {
		s.publish(tenantID, n.UserID, n)
	}
	s.logger.Info().Str("notification_id", n.ID.String()).Msg("notification created")
	return n, nil
}

// CreateOnce stores a notification under the id chosen by the sending service.
// A repeated delivery changes nothing and is not pushed again.
func (s *NotificationService) CreateOnce(ctx context.Context, tenantID, id uuid.UUID, req CreateNotificationRequest) (bool, error) {
	if tenantID == uuid.Nil || id == uuid.Nil {
		return false, apperrors.Wrap(apperrors.ErrBadRequest, "Firma oder Kennung fehlt.")
	}
	if err := req.validate(); err != nil {
		return false, err
	}
	n := &domain.Notification{
		ID: id, TenantID: tenantID, UserID: req.UserID, Type: req.Type, Title: req.Title, Message: req.Message,
		ReferenceID: req.ReferenceID, ReferenceType: req.ReferenceType,
	}
	created, err := s.repo.CreateOnce(ctx, n)
	if err != nil {
		return false, fmt.Errorf("create notification: %w", err)
	}
	if created && s.publish != nil {
		s.publish(tenantID, n.UserID, n)
	}
	return created, nil
}

func (s *NotificationService) List(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID, filter domain.NotificationFilter) ([]*domain.Notification, int64, error) {
	return s.repo.List(ctx, tenantID, userID, filter)
}

func (s *NotificationService) UnreadCount(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error) {
	return s.repo.UnreadCount(ctx, tenantID, userID)
}

func (s *NotificationService) MarkAsRead(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, userID uuid.UUID) error {
	return s.repo.MarkAsRead(ctx, id, tenantID, userID)
}

func (s *NotificationService) MarkAllRead(ctx context.Context, tenantID uuid.UUID, userID uuid.UUID) (int64, error) {
	return s.repo.MarkAllRead(ctx, tenantID, userID)
}
