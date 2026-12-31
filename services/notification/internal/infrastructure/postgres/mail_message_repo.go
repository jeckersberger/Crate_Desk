package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

const messageFrom = ` FROM mail_messages m LEFT JOIN mail_mailboxes b ON b.id = m.mailbox_id AND b.tenant_id = m.tenant_id `

// messageVisible: drafts belong to their author, everything else to those who
// may see the mailbox. $1 is the tenant and $2 the user of the token.
const messageVisible = `m.tenant_id = $1 AND CASE WHEN m.status = 'draft' THEN m.author_user_id = $2
	ELSE (b.type <> 'personal' OR b.owner_user_id = $2) END`

// Lists do not need the possibly large bodies.
const messageListColumns = `m.id, m.tenant_id, m.mailbox_id, COALESCE(b.label, ''), COALESCE(b.type, ''), m.author_user_id, m.direction, m.status, m.status_code, m.revision,
	m.from_address, m.from_name, m.to_addresses, m.cc_addresses, m.reply_to, m.subject, m.preview, m.is_truncated, m.message_id, m.in_reply_to, m.reference_ids,
	m.is_read, m.archived_at IS NOT NULL, m.project_id, m.project_name, m.received_at, m.sent_at, m.created_at, m.updated_at`

type MailMessageRepo struct{ pool *pgxpool.Pool }

func NewMailMessageRepo(pool *pgxpool.Pool) *MailMessageRepo { return &MailMessageRepo{pool: pool} }

func scanMessage(row pgx.Row, extra ...any) (*domain.MailMessage, error) {
	m := &domain.MailMessage{Attachments: []domain.MailAttachment{}}
	targets := []any{&m.ID, &m.TenantID, &m.MailboxID, &m.MailboxLabel, &m.MailboxType, &m.AuthorUserID, &m.Direction, &m.Status, &m.StatusCode, &m.Revision,
		&m.FromAddress, &m.FromName, &m.To, &m.Cc, &m.ReplyTo, &m.Subject, &m.Preview, &m.IsTruncated, &m.MessageID, &m.InReplyTo, &m.References,
		&m.IsRead, &m.IsArchived, &m.ProjectID, &m.ProjectName, &m.ReceivedAt, &m.SentAt, &m.CreatedAt, &m.UpdatedAt}
	if err := row.Scan(append(targets, extra...)...); err != nil {
		return nil, err
	}
	return m, nil
}

func (r *MailMessageRepo) List(ctx context.Context, actor domain.Actor, filter domain.MailFilter) ([]*domain.MailMessage, int64, error) {
	conditions := []string{messageVisible}
	args := []any{actor.TenantID, actor.UserID}
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, strings.ReplaceAll(condition, "?", fmt.Sprintf("$%d", len(args))))
	}
	add("m.direction = ?", filter.Direction)
	conditions = append(conditions, "m.status <> 'draft'")
	add("(m.archived_at IS NOT NULL) = ?", filter.Archived)
	if filter.MailboxType != "" {
		add("b.type = ?", filter.MailboxType)
	}
	if filter.MailboxID != nil {
		add("m.mailbox_id = ?", *filter.MailboxID)
	}
	if filter.ProjectID != nil {
		add("m.project_id = ?", *filter.ProjectID)
	}
	if filter.IsRead != nil {
		add("m.is_read = ?", *filter.IsRead)
	}
	if filter.Search != "" {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(filter.Search) + "%"
		add(`(m.subject ILIKE ? OR m.from_address ILIKE ? OR m.from_name ILIKE ? OR m.preview ILIKE ? OR array_to_string(m.to_addresses, ' ') ILIKE ?)`, pattern)
	}
	return listMessages(ctx, r.pool, strings.Join(conditions, " AND "), args, filter.Limit, filter.Offset)
}

func listMessages(ctx context.Context, pool *pgxpool.Pool, where string, args []any, limit, offset int) ([]*domain.MailMessage, int64, error) {
	var total int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*)`+messageFrom+`WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("mail_message_repo: count: %w", err)
	}
	query := fmt.Sprintf(`SELECT %s%sWHERE %s ORDER BY COALESCE(m.received_at, m.sent_at, m.updated_at) DESC, m.id LIMIT $%d OFFSET $%d`,
		messageListColumns, messageFrom, where, len(args)+1, len(args)+2)
	rows, err := pool.Query(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("mail_message_repo: list: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.MailMessage, error) { return scanMessage(row) })
	if err != nil {
		return nil, 0, fmt.Errorf("mail_message_repo: scan: %w", err)
	}
	return items, total, loadAttachments(ctx, pool, items)
}

// loadAttachments adds the attachment descriptions, never their content.
func loadAttachments(ctx context.Context, pool *pgxpool.Pool, items []*domain.MailMessage) error {
	if len(items) == 0 {
		return nil
	}
	byID := make(map[uuid.UUID]*domain.MailMessage, len(items))
	ids := make([]uuid.UUID, 0, len(items))
	for _, m := range items {
		byID[m.ID] = m
		ids = append(ids, m.ID)
	}
	rows, err := pool.Query(ctx, `SELECT message_id, id, filename, mime_type, size_bytes FROM mail_attachments
		WHERE tenant_id = $1 AND message_id = ANY($2) ORDER BY message_id, position`, items[0].TenantID, ids)
	if err != nil {
		return fmt.Errorf("mail_message_repo: attachments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var messageID uuid.UUID
		var a domain.MailAttachment
		if err = rows.Scan(&messageID, &a.ID, &a.Filename, &a.MIMEType, &a.Size); err != nil {
			return fmt.Errorf("mail_message_repo: scan attachment: %w", err)
		}
		byID[messageID].Attachments = append(byID[messageID].Attachments, a)
	}
	return rows.Err()
}

func (r *MailMessageRepo) UnreadCounts(ctx context.Context, actor domain.Actor) (*domain.MailUnreadCounts, error) {
	c := &domain.MailUnreadCounts{}
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE b.type = 'general'), COUNT(*) FILTER (WHERE b.type = 'invoices'), COUNT(*) FILTER (WHERE b.type = 'personal')`+
		messageFrom+`WHERE `+messageVisible+` AND m.direction = 'inbound' AND NOT m.is_read AND m.archived_at IS NULL`, actor.TenantID, actor.UserID).
		Scan(&c.Total, &c.General, &c.Invoices, &c.Personal)
	if err != nil {
		return nil, fmt.Errorf("mail_message_repo: unread counts: %w", err)
	}
	return c, nil
}

func (r *MailMessageRepo) Get(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.MailMessage, error) {
	return getMessage(ctx, r.pool, messageVisible+` AND m.id = $3`, actor.TenantID, actor.UserID, id)
}

func getMessage(ctx context.Context, pool *pgxpool.Pool, where string, args ...any) (*domain.MailMessage, error) {
	var bodyText, bodyHTML string
	m, err := scanMessage(pool.QueryRow(ctx, `SELECT `+messageListColumns+`, m.body_text, m.body_html`+messageFrom+`WHERE `+where, args...), &bodyText, &bodyHTML)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mail_message_repo: get: %w", err)
	}
	m.BodyText, m.BodyHTML = bodyText, bodyHTML
	return m, loadAttachments(ctx, pool, []*domain.MailMessage{m})
}

func (r *MailMessageRepo) GetAttachment(ctx context.Context, actor domain.Actor, messageID, attachmentID uuid.UUID) (*domain.MailAttachment, error) {
	a := &domain.MailAttachment{}
	err := r.pool.QueryRow(ctx, `SELECT a.id, a.filename, a.mime_type, a.size_bytes, a.data`+messageFrom+`
		JOIN mail_attachments a ON a.message_id = m.id AND a.tenant_id = m.tenant_id
		WHERE `+messageVisible+` AND m.id = $3 AND a.id = $4`, actor.TenantID, actor.UserID, messageID, attachmentID).
		Scan(&a.ID, &a.Filename, &a.MIMEType, &a.Size, &a.Data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mail_message_repo: attachment: %w", err)
	}
	return a, nil
}

func (r *MailMessageRepo) SetRead(ctx context.Context, actor domain.Actor, id uuid.UUID, read bool) error {
	return r.change(ctx, actor, id, `is_read = $4`, ` AND m.direction = 'inbound'`, read)
}

func (r *MailMessageRepo) SetArchived(ctx context.Context, actor domain.Actor, id uuid.UUID, archived bool) error {
	return r.change(ctx, actor, id, `archived_at = CASE WHEN $4 THEN COALESCE(x.archived_at, NOW()) END`, ` AND m.direction = 'inbound'`, archived)
}

func (r *MailMessageRepo) SetProject(ctx context.Context, actor domain.Actor, id uuid.UUID, projectID *uuid.UUID, projectName string) error {
	return r.change(ctx, actor, id, `project_id = $4, project_name = $5`, ` AND m.status <> 'draft'`, projectID, projectName)
}

func (r *MailMessageRepo) change(ctx context.Context, actor domain.Actor, id uuid.UUID, assignment, condition string, values ...any) error {
	tag, err := r.pool.Exec(ctx, `UPDATE mail_messages x SET `+assignment+`, updated_at = NOW() WHERE x.tenant_id = $1 AND x.id = (
		SELECT m.id`+messageFrom+`WHERE `+messageVisible+` AND m.id = $3`+condition+`)`, append([]any{actor.TenantID, actor.UserID, id}, values...)...)
	if err != nil {
		return fmt.Errorf("mail_message_repo: change: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}
