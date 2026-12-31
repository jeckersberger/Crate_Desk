package application

import (
	"context"
	"fmt"
	"html"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type notificationCreator interface {
	Create(ctx context.Context, tenantID uuid.UUID, req CreateNotificationRequest) (*domain.Notification, error)
}

type tenantMailer interface {
	Send(ctx context.Context, tenant uuid.UUID, req SendRequest) maildelivery.Outcome
}

// MailNotifier turns import results into notifications according to the
// preferences of each user.
type MailNotifier struct {
	notifications notificationCreator
	preferences   *PreferenceService
	mailer        tenantMailer
	logger        zerolog.Logger
}

func NewMailNotifier(notifications notificationCreator, preferences *PreferenceService, mailer tenantMailer, logger zerolog.Logger) *MailNotifier {
	return &MailNotifier{notifications: notifications, preferences: preferences, mailer: mailer, logger: logger.With().Str("service", "mail_notifier").Logger()}
}

// NewMail creates one notification per import, not one per message.
func (n *MailNotifier) NewMail(ctx context.Context, m *domain.Mailbox, unread []*domain.MailMessage) {
	request := CreateNotificationRequest{Type: "info", Title: "Neue E-Mail in " + m.Label, ReferenceID: &unread[0].ID, ReferenceType: "mail_message"}
	if len(unread) == 1 {
		sender := unread[0].FromName
		if sender == "" {
			sender = unread[0].FromAddress
		}
		request.Message = limitText(sender+": "+unread[0].Subject, 300)
	} else {
		request.Title = fmt.Sprintf("%d neue E-Mails in %s", len(unread), m.Label)
	}
	for _, userID := range n.newMailRecipients(ctx, m) {
		n.create(ctx, m.TenantID, userID, request)
	}
}

func (n *MailNotifier) newMailRecipients(ctx context.Context, m *domain.Mailbox) []uuid.UUID {
	if m.Type == domain.MailboxPersonal {
		if pref := n.preference(ctx, m.TenantID, *m.OwnerUserID, domain.PrefMailPersonal, domain.ChannelInApp); pref != nil {
			return []uuid.UUID{*m.OwnerUserID}
		}
		return nil
	}
	users, err := n.preferences.SubscribedUsers(ctx, m.TenantID, domain.PrefMailShared, domain.ChannelInApp)
	if err != nil {
		n.logger.Error().Err(err).Msg("load recipients")
	}
	return users
}

// SyncFailed informs the person who set up the mailbox.
func (n *MailNotifier) SyncFailed(ctx context.Context, m *domain.Mailbox, code string) {
	title := "E-Mail-Abruf gestört: " + m.Label
	text := fmt.Sprintf("Das Postfach %s konnte mehrfach nicht abgerufen werden. %s", m.Email, domain.MailCodeText(code))
	if n.preference(ctx, m.TenantID, m.CreatedBy, domain.PrefMailSyncFailed, domain.ChannelInApp) != nil {
		n.create(ctx, m.TenantID, m.CreatedBy, CreateNotificationRequest{Type: "warning", Title: title, Message: text, ReferenceID: &m.ID, ReferenceType: "mailbox"})
	}
	pref := n.preference(ctx, m.TenantID, m.CreatedBy, domain.PrefMailSyncFailed, domain.ChannelEmail)
	if pref == nil || pref.RecipientEmail == "" {
		return
	}
	body := "<p>" + html.EscapeString(text) + "</p><p>Die Einstellungen finden Sie in CrateDesk unter Einstellungen &gt; E-Mail-Konten.</p>"
	if outcome := n.mailer.Send(ctx, m.TenantID, SendRequest{To: pref.RecipientEmail, Subject: title, HTMLBody: body}); outcome.Status != "accepted" {
		n.logger.Warn().Str("code", outcome.Code).Msg("notification e-mail not accepted")
	}
}

// preference returns the enabled preference or nil when it is switched off.
func (n *MailNotifier) preference(ctx context.Context, tenantID, userID uuid.UUID, prefType, channel string) *domain.NotificationPreference {
	all, err := n.preferences.List(ctx, tenantID, userID)
	if err != nil {
		n.logger.Error().Err(err).Msg("load preferences")
		return nil
	}
	for _, pref := range all {
		if pref.Type == prefType && pref.Channel == channel && pref.Enabled {
			return pref
		}
	}
	return nil
}

func (n *MailNotifier) create(ctx context.Context, tenantID, userID uuid.UUID, request CreateNotificationRequest) {
	request.UserID = userID
	request.Title = limitText(request.Title, 200)
	if _, err := n.notifications.Create(ctx, tenantID, request); err != nil {
		n.logger.Error().Err(err).Msg("create notification")
	}
}

func limitText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit-1]) + "…"
}
