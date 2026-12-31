package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

const maxMailboxPassword = 1024

// MailboxInput carries new settings. An empty password keeps the stored one.
type MailboxInput struct {
	domain.MailboxSettings
	Password string
}

// ConnectionResult is the outcome of one tested protocol.
type ConnectionResult struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message" translate:"true"`
}

type MailboxTestResult struct {
	IMAP ConnectionResult `json:"imap"`
	SMTP ConnectionResult `json:"smtp"`
}

// MailboxSecrets seals mailbox passwords with the key shared with the auth
// service. Tenant and mailbox are bound to the ciphertext.
type MailboxSecrets struct{ codec *maildelivery.Codec }

func NewMailboxSecrets(codec *maildelivery.Codec) *MailboxSecrets {
	return &MailboxSecrets{codec: codec}
}

func passwordPurpose(id uuid.UUID) string { return "mailbox-password:" + id.String() }

func (s *MailboxSecrets) seal(tenantID, id uuid.UUID, password string) ([]byte, error) {
	return s.codec.Seal(tenantID, passwordPurpose(id), []byte(password))
}

func (s *MailboxSecrets) open(m *domain.Mailbox) (string, error) {
	password, err := s.codec.Open(m.TenantID, passwordPurpose(m.ID), m.SealedPassword)
	if err != nil {
		return "", &domain.InboxError{Code: "password_unavailable"}
	}
	return string(password), nil
}

// MailboxService manages mailboxes. Personal ones belong to their owner
// alone, shared ones are administered by admins and managers.
type MailboxService struct {
	repo      domain.MailboxRepository
	secrets   *MailboxSecrets
	inbox     domain.InboxClient
	transport domain.MailTransport
}

func NewMailboxService(repo domain.MailboxRepository, secrets *MailboxSecrets, inbox domain.InboxClient, transport domain.MailTransport) *MailboxService {
	return &MailboxService{repo: repo, secrets: secrets, inbox: inbox, transport: transport}
}

func (s *MailboxService) List(ctx context.Context, actor domain.Actor) ([]*domain.Mailbox, error) {
	return s.repo.List(ctx, actor)
}

func (s *MailboxService) Create(ctx context.Context, actor domain.Actor, input MailboxInput) (*domain.Mailbox, error) {
	settings, err := checkedSettings(input)
	if err != nil {
		return nil, err
	}
	if input.Password == "" {
		return nil, badRequest("Bitte das Passwort des Postfachs angeben.")
	}
	m := &domain.Mailbox{MailboxSettings: settings, TenantID: actor.TenantID, CreatedBy: actor.UserID}
	if settings.Type == domain.MailboxPersonal {
		m.OwnerUserID = &actor.UserID
	}
	if !m.CanManage(actor) {
		return nil, errSharedMailbox
	}
	err = s.repo.Create(ctx, m, func(id uuid.UUID) ([]byte, error) {
		return s.secrets.seal(actor.TenantID, id, input.Password)
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (s *MailboxService) Update(ctx context.Context, actor domain.Actor, id uuid.UUID, input MailboxInput) (*domain.Mailbox, error) {
	m, err := s.managed(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	settings, err := checkedSettings(input)
	if err != nil {
		return nil, err
	}
	if (settings.Type == domain.MailboxPersonal) != (m.Type == domain.MailboxPersonal) {
		return nil, badRequest("Ein persönliches Postfach kann nicht in ein gemeinsames umgewandelt werden und umgekehrt.")
	}
	if input.Password == "" && m.NeedsNewPassword(settings) {
		return nil, apperrors.New("PASSWORD_REQUIRED", "Bei geändertem Server, Port oder Benutzernamen muss das Passwort neu eingegeben werden.", 400)
	}
	if input.Password != "" {
		if m.SealedPassword, err = s.secrets.seal(actor.TenantID, m.ID, input.Password); err != nil {
			return nil, err
		}
	}
	newSource := m.ChangesSource(settings)
	m.MailboxSettings = settings
	if err = s.repo.Update(ctx, m, newSource); err != nil {
		return nil, err
	}
	return m, nil
}

func (s *MailboxService) Remove(ctx context.Context, actor domain.Actor, id uuid.UUID) error {
	m, err := s.managed(ctx, actor, id)
	if err != nil {
		return err
	}
	return s.repo.Remove(ctx, actor, m)
}

// Test signs in to both servers without reading or sending anything.
func (s *MailboxService) Test(ctx context.Context, actor domain.Actor, id uuid.UUID) (*MailboxTestResult, error) {
	m, err := s.managed(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	password, err := s.secrets.open(m)
	if err != nil {
		failed := connectionResult(inboxCode(err))
		return &MailboxTestResult{IMAP: failed, SMTP: failed}, nil
	}
	imap := make(chan string, 1)
	go func() {
		session, openErr := s.inbox.Open(ctx, m.MailboxSettings, password)
		if openErr != nil {
			imap <- inboxCode(openErr)
			return
		}
		session.Close()
		imap <- "login_ok"
	}()
	smtp := s.transport.Verify(ctx, m.SMTPConfig(password))
	return &MailboxTestResult{IMAP: connectionResult(<-imap), SMTP: connectionResult(smtp.Code)}, nil
}

func (s *MailboxService) managed(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.Mailbox, error) {
	m, err := s.repo.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !m.CanManage(actor) {
		return nil, errSharedMailbox
	}
	return m, nil
}

var errSharedMailbox = apperrors.Wrap(apperrors.ErrForbidden, "Gemeinsame Postfächer dürfen nur Administratoren und Manager verwalten.")

func checkedSettings(input MailboxInput) (domain.MailboxSettings, error) {
	s := input.MailboxSettings
	for _, field := range []*string{&s.Label, &s.Email, &s.SenderName, &s.IMAPHost, &s.SMTPHost, &s.Username} {
		*field = strings.TrimSpace(*field)
	}
	s.IMAPHost, s.SMTPHost = strings.ToLower(s.IMAPHost), strings.ToLower(s.SMTPHost)
	if err := s.Validate(); err != nil {
		return s, badRequest(err.Error())
	}
	if len(input.Password) > maxMailboxPassword || strings.ContainsAny(input.Password, "\r\n\x00") {
		return s, badRequest("Das Passwort ist zu lang oder enthält ungültige Zeichen.")
	}
	return s, nil
}

func connectionResult(code string) ConnectionResult {
	return ConnectionResult{OK: code == "login_ok", Code: code, Message: domain.MailCodeText(code)}
}

func inboxCode(err error) string {
	var inboxErr *domain.InboxError
	if errors.As(err, &inboxErr) {
		return inboxErr.Code
	}
	return "internal_error"
}

func badRequest(message string) error { return apperrors.Wrap(apperrors.ErrBadRequest, message) }
