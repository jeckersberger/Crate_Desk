package domain

import (
	"errors"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
)

const (
	MailboxGeneral  = "general"
	MailboxInvoices = "invoices"
	MailboxPersonal = "personal"

	TLSImplicit = "implicit"
	TLSStart    = "starttls"
)

// Message states. Inbound messages are always "received"; outbound messages
// move draft -> sending -> accepted | failed | unknown; failed ones may be edited again.
const (
	MailReceived = "received"
	MailDraft    = "draft"
	MailSending  = "sending"
	MailAccepted = "accepted"
	MailFailed   = "failed"
	MailUnknown  = "unknown"
)

// Limits shared by drafts, sending and import.
const (
	MaxMailAttachments     = 10
	MaxMailAttachmentBytes = 10 << 20
	MaxMailBodyBytes       = 1 << 20
	MaxMailRecipients      = 50
)

var (
	ErrMailTransition = errors.New("mail status transition not allowed")
	ErrMailRevision   = errors.New("mail draft was changed elsewhere")
)

// Actor is the signed-in user on whose behalf the mail module works.
type Actor struct {
	TenantID uuid.UUID
	UserID   uuid.UUID
	Email    string
	Role     string
}

// ManagesShared reports whether the user may administer shared mailboxes.
func (a Actor) ManagesShared() bool { return a.Role == "admin" || a.Role == "manager" }

// MailboxSettings are the user-editable connection settings, without password.
type MailboxSettings struct {
	Type        string
	Label       string
	Email       string
	SenderName  string
	IMAPHost    string
	IMAPPort    int
	IMAPTLSMode string
	SMTPHost    string
	SMTPPort    int
	SMTPTLSMode string
	Username    string
}

type Mailbox struct {
	MailboxSettings
	ID             uuid.UUID
	TenantID       uuid.UUID
	OwnerUserID    *uuid.UUID
	CreatedBy      uuid.UUID
	SealedPassword []byte
	SyncGeneration int
	UIDValidity    uint32
	LastUID        uint32
	LastSyncAt     *time.Time
	SyncError      string
	SyncFailures   int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// CanManage reports whether the actor may change, test or remove the mailbox.
func (m *Mailbox) CanManage(actor Actor) bool {
	if m.Type == MailboxPersonal {
		return m.OwnerUserID != nil && *m.OwnerUserID == actor.UserID
	}
	return actor.ManagesShared()
}

// Validate checks the settings with the same rules as the SMTP transport.
func (s MailboxSettings) Validate() error {
	switch {
	case !slices.Contains([]string{MailboxGeneral, MailboxInvoices, MailboxPersonal}, s.Type):
		return errors.New("Bitte einen gültigen Postfachtyp wählen.")
	case s.Label == "" || !shortText(s.Label, 200):
		return errors.New("Bitte eine Bezeichnung mit höchstens 200 Zeichen angeben.")
	case !maildelivery.ValidAddress(s.Email):
		return errors.New("Bitte eine gültige E-Mail-Adresse angeben.")
	case s.Username == "" || len(s.Username) > 320 || !shortText(s.Username, 320):
		return errors.New("Bitte einen gültigen Benutzernamen angeben.")
	}
	imap := maildelivery.Config{Host: s.IMAPHost, Port: s.IMAPPort, TLSMode: s.IMAPTLSMode, SenderEmail: s.Email}
	if maildelivery.ValidateConfig(imap) != nil {
		return errors.New("Bitte IMAP-Server, Port und Verschlüsselung prüfen.")
	}
	if maildelivery.ValidateConfig(s.SMTPConfig("")) != nil {
		return errors.New("Bitte SMTP-Server, Port, Verschlüsselung und Absendername prüfen.")
	}
	return nil
}

// SMTPConfig converts the settings for the shared SMTP transport.
func (s MailboxSettings) SMTPConfig(password string) maildelivery.Config {
	return maildelivery.Config{
		Host: s.SMTPHost, Port: s.SMTPPort, TLSMode: s.SMTPTLSMode,
		Username: s.Username, Password: password,
		SenderEmail: s.Email, SenderName: s.SenderName,
	}
}

// NeedsNewPassword is true when the stored password would be sent to another
// server or account. Otherwise an editor could redirect a password he does not know.
func (s MailboxSettings) NeedsNewPassword(next MailboxSettings) bool {
	return !strings.EqualFold(s.IMAPHost, next.IMAPHost) || !strings.EqualFold(s.SMTPHost, next.SMTPHost) ||
		s.IMAPPort != next.IMAPPort || s.SMTPPort != next.SMTPPort || s.Username != next.Username
}

// ChangesSource is true when received UIDs of the old account become meaningless.
func (s MailboxSettings) ChangesSource(next MailboxSettings) bool {
	return !strings.EqualFold(s.IMAPHost, next.IMAPHost) || s.IMAPPort != next.IMAPPort || s.Username != next.Username
}

type MailAttachment struct {
	ID       uuid.UUID `json:"id"`
	Filename string    `json:"filename"`
	MIMEType string    `json:"mime_type"`
	Size     int64     `json:"size_bytes"`
	Data     []byte    `json:"-"`
}

type MailMessage struct {
	ID           uuid.UUID        `json:"id"`
	TenantID     uuid.UUID        `json:"-"`
	MailboxID    *uuid.UUID       `json:"mailbox_id"`
	MailboxLabel string           `json:"mailbox_label"`
	MailboxType  string           `json:"mailbox_type"`
	AuthorUserID *uuid.UUID       `json:"author_user_id"`
	Direction    string           `json:"direction"`
	Status       string           `json:"status"`
	StatusCode   string           `json:"status_code"`
	StatusText   string           `json:"status_text" translate:"true"`
	Revision     int64            `json:"revision"`
	FromAddress  string           `json:"from_address"`
	FromName     string           `json:"from_name"`
	To           []string         `json:"to"`
	Cc           []string         `json:"cc"`
	ReplyTo      string           `json:"reply_to"`
	Subject      string           `json:"subject"`
	Preview      string           `json:"preview"`
	BodyText     string           `json:"body_text"`
	BodyHTML     string           `json:"body_html"`
	IsTruncated  bool             `json:"is_truncated"`
	MessageID    string           `json:"-"`
	InReplyTo    string           `json:"-"`
	References   []string         `json:"-"`
	UID          uint32           `json:"-"`
	ContentHash  []byte           `json:"-"`
	IsRead       bool             `json:"is_read"`
	IsArchived   bool             `json:"is_archived"`
	ProjectID    *uuid.UUID       `json:"project_id"`
	ProjectName  string           `json:"project_name"`
	ReceivedAt   *time.Time       `json:"received_at"`
	SentAt       *time.Time       `json:"sent_at"`
	CreatedAt    time.Time        `json:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at"`
	Attachments  []MailAttachment `json:"attachments"`
}

var mailTransitions = map[string][]string{
	MailDraft:   {MailSending},
	MailFailed:  {MailSending, MailDraft},
	MailSending: {MailAccepted, MailFailed, MailUnknown},
}

// CanTransition is the only place that decides about status changes.
func CanTransition(from, to string) bool { return slices.Contains(mailTransitions[from], to) }

// IsEditable reports whether content and attachments may still change.
func (m *MailMessage) IsEditable() bool { return m.Status == MailDraft || m.Status == MailFailed }

// ReplyThread returns the headers that attach an answer to this message.
func (m *MailMessage) ReplyThread() (inReplyTo string, references []string) {
	if m.MessageID == "" {
		return "", nil
	}
	references = append(references, m.References...)
	if len(references) > 20 {
		references = references[len(references)-20:]
	}
	return m.MessageID, append(references, m.MessageID)
}

type MailFilter struct {
	Direction   string
	MailboxType string
	MailboxID   *uuid.UUID
	ProjectID   *uuid.UUID
	IsRead      *bool
	Archived    bool
	Search      string
	Limit       int
	Offset      int
}

// MailUnreadCounts holds unread, not archived inbound messages per mailbox type.
type MailUnreadCounts struct {
	Total    int64 `json:"total"`
	General  int64 `json:"general"`
	Invoices int64 `json:"invoices"`
	Personal int64 `json:"personal"`
}

// MailPreview condenses a text body to one short line for lists.
func MailPreview(value string) string {
	const limit = 200
	value = strings.ToValidUTF8(value[:min(len(value), 8000)], "")
	runes := []rune(strings.Join(strings.Fields(value), " "))
	preview := string(runes[:min(len(runes), limit)])
	if len(runes) > limit {
		preview += "…"
	}
	return preview
}

// SafeFilename returns a plain file name that mail headers can carry.
func SafeFilename(name string) string {
	const limit = 200
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, strings.TrimSpace(strings.ToValidUTF8(name, "")))
	if name == "" || name == "." || name == ".." {
		return "anhang"
	}
	if len(name) <= limit {
		return name
	}
	extension := path.Ext(name)
	if len(extension) > 20 {
		extension = ""
	}
	return strings.ToValidUTF8(name[:limit-len(extension)], "") + extension
}

func shortText(value string, max int) bool {
	return len([]rune(value)) <= max && !strings.ContainsFunc(value, unicode.IsControl)
}
