package application

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// DeliveryService stellt Hinweise der anderen Dienste zu und beachtet dabei Rollen
// und Einstellungen.
type DeliveryService struct {
	notifications *NotificationService
	preferences   *PreferenceService
	directory     domain.RecipientDirectory
}

func NewDeliveryService(notifications *NotificationService, preferences *PreferenceService, directory domain.RecipientDirectory) *DeliveryService {
	return &DeliveryService{notifications: notifications, preferences: preferences, directory: directory}
}

// Deliver meldet, ob etwas Neues gespeichert wurde. Ein Fehler bedeutet: später
// wiederholen; schon Zugestelltes entsteht dabei nicht doppelt.
func (s *DeliveryService) Deliver(ctx context.Context, tenantID, id uuid.UUID, req CreateNotificationRequest) (bool, error) {
	option, known := domain.OptionFor(req.Type, domain.ChannelInApp)
	if !known {
		return s.notifications.CreateOnce(ctx, tenantID, id, req)
	}
	toAll := len(option.Roles) > 0
	if toAll != (req.UserID == uuid.Nil) {
		return false, apperrors.Wrap(apperrors.ErrBadRequest, "Der Empfänger passt nicht zur Art der Benachrichtigung.")
	}
	users := []uuid.UUID{req.UserID}
	if toAll {
		var err error
		if users, err = s.directory.Recipients(ctx, tenantID, option.Roles); err != nil {
			return false, fmt.Errorf("find recipients: %w", err)
		}
	}
	users, err := s.preferences.Wanted(ctx, tenantID, req.Type, users)
	if err != nil {
		return false, err
	}
	stored := false
	for _, user := range users {
		single, key := req, id
		single.UserID = user
		if toAll {
			key = uuid.NewSHA1(id, user[:])
		}
		created, err := s.notifications.CreateOnce(ctx, tenantID, key, single)
		if err != nil {
			return false, err
		}
		stored = stored || created
	}
	return stored, nil
}

// Send implements notify.Sender für Hinweise, die dieser Dienst selbst zusammenstellt.
func (s *DeliveryService) Send(ctx context.Context, m notify.Message) error {
	req := CreateNotificationRequest{Type: m.Type, Title: m.Title, Message: m.Text, ReferenceID: m.ReferenceID, ReferenceType: m.ReferenceType}
	if m.UserID != nil {
		req.UserID = *m.UserID
	}
	_, err := s.Deliver(ctx, m.TenantID, m.ID, req)
	return err
}

var _ notify.Sender = (*DeliveryService)(nil)
