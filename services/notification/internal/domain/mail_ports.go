package domain

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
)

// MailboxRepository stores mailboxes. All reads are limited to mailboxes the
// actor may see: shared ones of the tenant and the actor's personal ones.
type MailboxRepository interface {
	List(ctx context.Context, actor Actor) ([]*Mailbox, error)
	Get(ctx context.Context, actor Actor, id uuid.UUID) (*Mailbox, error)
	// Create inserts the mailbox or reactivates a removed shared one with the same address.
	Create(ctx context.Context, m *Mailbox, seal func(id uuid.UUID) ([]byte, error)) error
	Update(ctx context.Context, m *Mailbox, newSource bool) error
	// Remove deletes personal mailboxes with their messages and retires shared ones.
	Remove(ctx context.Context, actor Actor, m *Mailbox) error
}

// MailSyncRepository is used by the background import, not by user requests.
type MailSyncRepository interface {
	Due(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error)
	// Lease returns nil when the mailbox is removed or already being imported.
	Lease(ctx context.Context, id uuid.UUID, until time.Time) (*Mailbox, error)
	StartGeneration(ctx context.Context, m *Mailbox, uidValidity uint32) error
	// StoreInbound saves a batch and advances the position atomically.
	// It returns how many messages were not known before.
	StoreInbound(ctx context.Context, m *Mailbox, messages []*MailMessage, lastUID uint32) (int, error)
	Finish(ctx context.Context, m *Mailbox, syncError string, nextSync time.Time) error
	// Release gives the mailbox back without a result, e.g. when the service stops.
	Release(ctx context.Context, m *Mailbox) error
	ExpireSending(ctx context.Context, before time.Time) (int64, error)
}

type MailMessageRepository interface {
	List(ctx context.Context, actor Actor, filter MailFilter) ([]*MailMessage, int64, error)
	UnreadCounts(ctx context.Context, actor Actor) (*MailUnreadCounts, error)
	Get(ctx context.Context, actor Actor, id uuid.UUID) (*MailMessage, error)
	GetAttachment(ctx context.Context, actor Actor, messageID, attachmentID uuid.UUID) (*MailAttachment, error)
	SetRead(ctx context.Context, actor Actor, id uuid.UUID, read bool) error
	SetArchived(ctx context.Context, actor Actor, id uuid.UUID, archived bool) error
	SetProject(ctx context.Context, actor Actor, id uuid.UUID, projectID *uuid.UUID, projectName string) error
}

// OutboundWrite is one atomic change of a draft or failed message.
type OutboundWrite struct {
	Message          *MailMessage
	ExpectedRevision *int64
	KeepAttachments  []uuid.UUID
	NewAttachments   []MailAttachment
}

type MailOutboundRepository interface {
	ListDrafts(ctx context.Context, actor Actor, limit, offset int) ([]*MailMessage, int64, error)
	// GetOwn returns nil without error when the message does not exist yet.
	GetOwn(ctx context.Context, actor Actor, id uuid.UUID) (*MailMessage, error)
	// Save creates or replaces an editable message and its attachments.
	Save(ctx context.Context, actor Actor, write OutboundWrite) error
	AttachmentData(ctx context.Context, actor Actor, messageID uuid.UUID) ([]MailAttachment, error)
	Finish(ctx context.Context, actor Actor, id uuid.UUID, outcome maildelivery.Outcome, status string) error
	DeleteDraft(ctx context.Context, actor Actor, id uuid.UUID) error
}

// InboxSession is one read-only IMAP connection to the INBOX.
type InboxSession interface {
	UIDValidity() uint32
	// NewUIDs lists UIDs above lastUID in ascending order. Without a known
	// position (lastUID 0) only the newest initialLimit messages are listed.
	NewUIDs(lastUID uint32, initialLimit uint32) ([]uint32, error)
	Fetch(uids []uint32) ([]*MailMessage, error)
	Close()
}

type InboxClient interface {
	Open(ctx context.Context, settings MailboxSettings, password string) (InboxSession, error)
}

// MailTransport sends over the mailbox's own SMTP server.
type MailTransport interface {
	maildelivery.Sender
	Verify(ctx context.Context, c maildelivery.Config) maildelivery.Outcome
}

// ProjectLookup resolves a project with the rights of the calling user.
type ProjectLookup interface {
	Name(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error)
}

// InboxError carries a stable code that is safe to store and display.
type InboxError struct{ Code string }

func (e *InboxError) Error() string { return "inbox: " + e.Code }
