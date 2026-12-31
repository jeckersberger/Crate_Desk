package application

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// ComposeInput is the content of a draft or of a message to send. ID is chosen
// by the client and makes repeated requests safe.
type ComposeInput struct {
	ID               uuid.UUID
	ExpectedRevision *int64
	MailboxID        *uuid.UUID
	To, Cc           []string
	Subject          string
	BodyText         string
	ProjectID        *uuid.UUID
	ReplyToMessageID *uuid.UUID
	// AttachmentIDs are stored attachments to keep or, when forwarding, to copy.
	AttachmentIDs  []uuid.UUID
	NewAttachments []domain.MailAttachment
}

// MailOutboundService stores drafts and sends messages over a mailbox.
type MailOutboundService struct {
	repo      domain.MailOutboundRepository
	messages  domain.MailMessageRepository
	mailboxes domain.MailboxRepository
	secrets   *MailboxSecrets
	transport maildelivery.Sender
	projects  domain.ProjectLookup
	logger    zerolog.Logger
}

func NewMailOutboundService(repo domain.MailOutboundRepository, messages domain.MailMessageRepository, mailboxes domain.MailboxRepository,
	secrets *MailboxSecrets, transport maildelivery.Sender, projects domain.ProjectLookup, logger zerolog.Logger) *MailOutboundService {
	return &MailOutboundService{repo: repo, messages: messages, mailboxes: mailboxes, secrets: secrets, transport: transport, projects: projects,
		logger: logger.With().Str("service", "mail_outbound").Logger()}
}

func (s *MailOutboundService) ListDrafts(ctx context.Context, actor domain.Actor, limit, offset int) ([]*domain.MailMessage, int64, error) {
	return s.repo.ListDrafts(ctx, actor, limit, offset)
}

func (s *MailOutboundService) DeleteDraft(ctx context.Context, actor domain.Actor, id uuid.UUID) error {
	return s.repo.DeleteDraft(ctx, actor, id)
}

// SaveDraft creates or replaces a draft. Incomplete recipients are allowed.
func (s *MailOutboundService) SaveDraft(ctx context.Context, actor domain.Actor, authorization string, input ComposeInput) (*domain.MailMessage, error) {
	existing, err := s.repo.GetOwn(ctx, actor, input.ID)
	if err != nil {
		return nil, err
	}
	m, _, err := s.compose(ctx, actor, authorization, input, existing)
	if err != nil {
		return nil, err
	}
	m.Status = domain.MailDraft
	if err = s.save(ctx, actor, input, m); err != nil {
		return nil, draftError(err)
	}
	return described(s.repo.GetOwn(ctx, actor, input.ID))
}

// Send transmits a message at most once per ID. The returned status says
// whether the mail server accepted it; acceptance is not proof of delivery.
func (s *MailOutboundService) Send(ctx context.Context, actor domain.Actor, authorization string, input ComposeInput) (*domain.MailMessage, error) {
	existing, err := s.repo.GetOwn(ctx, actor, input.ID)
	if err != nil {
		return nil, err
	}
	if existing != nil && !existing.IsEditable() {
		return describeStatus(existing), nil
	}
	m, mailbox, err := s.compose(ctx, actor, authorization, input, existing)
	if err != nil {
		return nil, err
	}
	if err = checkSendable(m, mailbox); err != nil {
		return nil, err
	}
	m.Status = domain.MailSending
	m.FromAddress, m.FromName = mailbox.Email, mailbox.SenderName
	m.MessageID = m.ID.String() + mailbox.Email[strings.LastIndex(mailbox.Email, "@"):]
	err = s.save(ctx, actor, input, m)
	if errors.Is(err, domain.ErrMailTransition) {
		return described(s.repo.GetOwn(ctx, actor, input.ID)) // A parallel request was faster.
	}
	if err != nil {
		return nil, draftError(err)
	}
	// From here on the message must reach a final state even if the browser disconnects.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
	defer cancel()
	outcome := s.transmit(ctx, actor, mailbox, m)
	if err = s.repo.Finish(ctx, actor, m.ID, outcome, outcomeStatus(outcome)); err != nil {
		s.logger.Error().Err(err).Str("message_id", m.ID.String()).Str("code", outcome.Code).Msg("send result not stored")
		return nil, err
	}
	s.logger.Info().Str("message_id", m.ID.String()).Str("code", outcome.Code).Msg("mail handed to transport")
	return described(s.repo.GetOwn(ctx, actor, m.ID))
}

func (s *MailOutboundService) transmit(ctx context.Context, actor domain.Actor, mailbox *domain.Mailbox, m *domain.MailMessage) maildelivery.Outcome {
	password, err := s.secrets.open(mailbox)
	if err != nil {
		return maildelivery.Outcome{Status: "failure", Code: inboxCode(err)}
	}
	attachments, err := s.repo.AttachmentData(ctx, actor, m.ID)
	if err != nil {
		s.logger.Error().Err(err).Msg("load attachments")
		return maildelivery.Outcome{Status: "failure", Code: "internal_error"}
	}
	message := maildelivery.Message{To: m.To[0], AdditionalTo: m.To[1:], Cc: m.Cc, Subject: m.Subject, TextBody: m.BodyText,
		MessageID: m.MessageID, InReplyTo: m.InReplyTo, References: m.References}
	for _, a := range attachments {
		message.Attachments = append(message.Attachments, maildelivery.Attachment{Filename: domain.SafeFilename(a.Filename), MIMEType: a.MIMEType, Data: a.Data})
	}
	return s.transport.Send(ctx, mailbox.SMTPConfig(password), message)
}

func outcomeStatus(outcome maildelivery.Outcome) string {
	switch outcome.Status {
	case "accepted":
		return domain.MailAccepted
	case "failure":
		return domain.MailFailed
	default:
		return domain.MailUnknown
	}
}

func (s *MailOutboundService) save(ctx context.Context, actor domain.Actor, input ComposeInput, m *domain.MailMessage) error {
	return s.repo.Save(ctx, actor, domain.OutboundWrite{Message: m, ExpectedRevision: input.ExpectedRevision, KeepAttachments: input.AttachmentIDs, NewAttachments: input.NewAttachments})
}

// compose validates the input and resolves mailbox, project and thread.
func (s *MailOutboundService) compose(ctx context.Context, actor domain.Actor, authorization string, input ComposeInput, existing *domain.MailMessage) (*domain.MailMessage, *domain.Mailbox, error) {
	if err := checkCompose(&input); err != nil {
		return nil, nil, err
	}
	m := &domain.MailMessage{ID: input.ID, TenantID: actor.TenantID, MailboxID: input.MailboxID, To: input.To, Cc: input.Cc,
		Subject: input.Subject, BodyText: input.BodyText, Preview: domain.MailPreview(input.BodyText), ProjectID: input.ProjectID, References: []string{}}
	var mailbox *domain.Mailbox
	var err error
	if input.MailboxID != nil {
		if mailbox, err = s.mailboxes.Get(ctx, actor, *input.MailboxID); errors.Is(err, apperrors.ErrNotFound) {
			return nil, nil, apperrors.Wrap(apperrors.ErrNotFound, "Das gewählte Postfach ist nicht mehr vorhanden.")
		}
		if err != nil {
			return nil, nil, err
		}
	}
	if existing != nil {
		m.InReplyTo, m.References = existing.InReplyTo, existing.References
	}
	if input.ReplyToMessageID != nil {
		original, getErr := s.messages.Get(ctx, actor, *input.ReplyToMessageID)
		if getErr != nil {
			return nil, nil, getErr
		}
		m.InReplyTo, m.References = original.ReplyThread()
	}
	if m.References == nil {
		m.References = []string{}
	}
	if input.ProjectID != nil {
		if existing != nil && existing.ProjectID != nil && *existing.ProjectID == *input.ProjectID {
			m.ProjectName = existing.ProjectName
		} else if m.ProjectName, err = s.projects.Name(ctx, authorization, actor.TenantID, *input.ProjectID); err != nil {
			return nil, nil, err
		}
	}
	return m, mailbox, nil
}

func checkCompose(input *ComposeInput) error {
	if input.ID == uuid.Nil {
		return badRequest("Die Nachricht hat keine Kennung.")
	}
	input.Subject = strings.TrimSpace(input.Subject)
	if len(input.Subject) > 900 || strings.ContainsFunc(input.Subject, unicode.IsControl) {
		return badRequest("Der Betreff ist zu lang oder enthält ungültige Zeichen.")
	}
	input.BodyText = strings.ReplaceAll(strings.ReplaceAll(input.BodyText, "\r\n", "\n"), "\x00", "")
	if len(input.BodyText) > domain.MaxMailBodyBytes {
		return badRequest("Der Text ist zu lang.")
	}
	input.To, input.Cc = cleanAddresses(input.To), cleanAddresses(input.Cc)
	if len(input.To)+len(input.Cc) > domain.MaxMailRecipients {
		return badRequest("Höchstens 50 Empfänger sind möglich.")
	}
	for _, address := range append(append([]string{}, input.To...), input.Cc...) {
		if len(address) > 254 || strings.ContainsFunc(address, unicode.IsControl) {
			return badRequest("Eine Empfängeradresse ist ungültig.")
		}
	}
	input.AttachmentIDs = uniqueIDs(input.AttachmentIDs)
	if len(input.AttachmentIDs)+len(input.NewAttachments) > domain.MaxMailAttachments {
		return badRequest("Höchstens 10 Anhänge sind möglich.")
	}
	return nil
}

func checkSendable(m *domain.MailMessage, mailbox *domain.Mailbox) error {
	switch {
	case mailbox == nil:
		return badRequest("Bitte ein Postfach für den Versand wählen.")
	case len(m.To) == 0:
		return badRequest("Bitte mindestens einen Empfänger angeben.")
	case m.Subject == "":
		return badRequest("Bitte einen Betreff angeben.")
	case strings.TrimSpace(m.BodyText) == "":
		return badRequest("Bitte einen Text eingeben.")
	}
	for _, address := range append(append([]string{}, m.To...), m.Cc...) {
		if !maildelivery.ValidAddress(address) {
			return badRequest("Diese Adresse ist ungültig: " + address)
		}
	}
	return nil
}

func cleanAddresses(values []string) []string {
	result := []string{}
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}

func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	result := []uuid.UUID{}
	for _, id := range ids {
		if !slices.Contains(result, id) {
			result = append(result, id)
		}
	}
	return result
}

func draftError(err error) error {
	switch {
	case errors.Is(err, domain.ErrMailRevision):
		return apperrors.New("DRAFT_CHANGED", "Dieser Entwurf wurde inzwischen an anderer Stelle geändert. Bitte neu öffnen.", http.StatusConflict)
	case errors.Is(err, domain.ErrMailTransition):
		return apperrors.New("ALREADY_SENT", "Diese Nachricht wurde bereits versendet und kann nicht mehr geändert werden.", http.StatusConflict)
	}
	return err
}
