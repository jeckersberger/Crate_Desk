package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// errMailboxChanged stops an import whose mailbox was edited or removed meanwhile.
var errMailboxChanged = errors.New("mail_sync_repo: mailbox changed during import")

// MailSyncRepo serves the background import across all tenants. Every write
// takes tenant and mailbox from the leased row, never from request data.
type MailSyncRepo struct{ pool *pgxpool.Pool }

func NewMailSyncRepo(pool *pgxpool.Pool) *MailSyncRepo { return &MailSyncRepo{pool: pool} }

func (r *MailSyncRepo) Due(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	rows, err := r.pool.Query(ctx, `SELECT id FROM mail_mailboxes WHERE deleted_at IS NULL AND next_sync_at <= $1
		AND (sync_lease_until IS NULL OR sync_lease_until < $1) ORDER BY next_sync_at LIMIT $2`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("mail_sync_repo: due: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (r *MailSyncRepo) Lease(ctx context.Context, id uuid.UUID, until time.Time) (*domain.Mailbox, error) {
	m, err := scanMailbox(r.pool.QueryRow(ctx, `UPDATE mail_mailboxes SET sync_lease_until = $2
		WHERE id = $1 AND deleted_at IS NULL AND (sync_lease_until IS NULL OR sync_lease_until < NOW()) RETURNING `+mailboxColumns, id, until))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("mail_sync_repo: lease: %w", err)
	}
	return m, nil
}

func (r *MailSyncRepo) StartGeneration(ctx context.Context, m *domain.Mailbox, uidValidity uint32) error {
	step := 1
	if m.UIDValidity == 0 {
		step = 0 // First import of this source.
	}
	err := r.pool.QueryRow(ctx, `UPDATE mail_mailboxes SET sync_generation = sync_generation + $4, uid_validity = $3, last_uid = 0
		WHERE id = $1 AND updated_at = $2 AND deleted_at IS NULL RETURNING sync_generation`, m.ID, m.UpdatedAt, int64(uidValidity), step).Scan(&m.SyncGeneration)
	if errors.Is(err, pgx.ErrNoRows) {
		return errMailboxChanged
	}
	if err != nil {
		return fmt.Errorf("mail_sync_repo: start generation: %w", err)
	}
	m.UIDValidity, m.LastUID = uidValidity, 0
	return nil
}

func (r *MailSyncRepo) StoreInbound(ctx context.Context, m *domain.Mailbox, messages []*domain.MailMessage, lastUID uint32) (int, error) {
	added := 0
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE mail_mailboxes SET last_uid = GREATEST(last_uid, $4)
			WHERE id = $1 AND updated_at = $2 AND sync_generation = $3 AND deleted_at IS NULL`, m.ID, m.UpdatedAt, m.SyncGeneration, int64(lastUID))
		if err != nil {
			return fmt.Errorf("mail_sync_repo: advance: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errMailboxChanged
		}
		for _, message := range messages {
			isNew, storeErr := storeInbound(ctx, tx, m, message)
			if storeErr != nil {
				return storeErr
			}
			if isNew {
				added++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	m.LastUID = max(m.LastUID, lastUID)
	return added, nil
}

func storeInbound(ctx context.Context, tx pgx.Tx, m *domain.Mailbox, message *domain.MailMessage) (bool, error) {
	// After a UIDVALIDITY change the server lists known messages under new UIDs.
	tag, err := tx.Exec(ctx, `UPDATE mail_messages SET sync_generation = $3, uid = $4 WHERE id = (
			SELECT id FROM mail_messages WHERE tenant_id = $1 AND mailbox_id = $2 AND direction = 'inbound' AND sync_generation < $3
			AND (content_hash = $5 OR (message_id <> '' AND message_id = $6 AND from_address = $7)) LIMIT 1)`,
		m.TenantID, m.ID, m.SyncGeneration, int64(message.UID), message.ContentHash, message.MessageID, message.FromAddress)
	if err != nil {
		return false, fmt.Errorf("mail_sync_repo: match known message: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return false, nil
	}
	message.ID = uuid.New()
	tag, err = tx.Exec(ctx, `INSERT INTO mail_messages (id, tenant_id, mailbox_id, direction, status, from_address, from_name, to_addresses, cc_addresses,
			reply_to, subject, preview, body_text, body_html, is_truncated, message_id, in_reply_to, reference_ids, sync_generation, uid, content_hash, is_read, received_at)
		VALUES ($1,$2,$3,'inbound','received',$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
		ON CONFLICT (mailbox_id, sync_generation, uid) WHERE direction = 'inbound' DO NOTHING`,
		message.ID, m.TenantID, m.ID, message.FromAddress, message.FromName, message.To, message.Cc, message.ReplyTo, message.Subject, message.Preview,
		message.BodyText, message.BodyHTML, message.IsTruncated, message.MessageID, message.InReplyTo, message.References, m.SyncGeneration, int64(message.UID),
		message.ContentHash, message.IsRead, message.ReceivedAt)
	if err != nil {
		return false, fmt.Errorf("mail_sync_repo: insert message: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	return true, insertAttachments(ctx, tx, m.TenantID, message.ID, 0, message.Attachments)
}

func insertAttachments(ctx context.Context, tx pgx.Tx, tenantID, messageID uuid.UUID, offset int, attachments []domain.MailAttachment) error {
	for i, a := range attachments {
		if _, err := tx.Exec(ctx, `INSERT INTO mail_attachments (tenant_id, message_id, position, filename, mime_type, size_bytes, data) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			tenantID, messageID, offset+i, a.Filename, a.MIMEType, len(a.Data), a.Data); err != nil {
			return fmt.Errorf("mail: insert attachment: %w", err)
		}
	}
	return nil
}

func (r *MailSyncRepo) Finish(ctx context.Context, m *domain.Mailbox, syncError string, nextSync time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE mail_mailboxes SET sync_lease_until = NULL, next_sync_at = $3, sync_error = $4::text,
			sync_failures = CASE WHEN $4::text = '' THEN 0 ELSE sync_failures + 1 END,
			last_sync_at = CASE WHEN $4::text = '' THEN NOW() ELSE last_sync_at END
		WHERE id = $1 AND updated_at = $2`, m.ID, m.UpdatedAt, nextSync, syncError)
	if err != nil {
		return fmt.Errorf("mail_sync_repo: finish: %w", err)
	}
	return nil
}

func (r *MailSyncRepo) Release(ctx context.Context, m *domain.Mailbox) error {
	if _, err := r.pool.Exec(ctx, `UPDATE mail_mailboxes SET sync_lease_until = NULL WHERE id = $1 AND updated_at = $2`, m.ID, m.UpdatedAt); err != nil {
		return fmt.Errorf("mail_sync_repo: release: %w", err)
	}
	return nil
}

// ExpireSending marks messages whose sending process was interrupted. Whether
// the mail server accepted them can no longer be determined.
func (r *MailSyncRepo) ExpireSending(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE mail_messages SET status = 'unknown', status_code = 'interrupted', sent_at = updated_at, updated_at = NOW()
		WHERE status = 'sending' AND updated_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("mail_sync_repo: expire sending: %w", err)
	}
	return tag.RowsAffected(), nil
}
