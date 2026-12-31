package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

var errAttachmentLimit = apperrors.New("ATTACHMENTS_TOO_LARGE", "Höchstens 10 Anhänge mit zusammen 10 MB sind möglich.", http.StatusBadRequest)

// MailOutboundRepo stores drafts and sent messages of their author.
type MailOutboundRepo struct{ pool *pgxpool.Pool }

func NewMailOutboundRepo(pool *pgxpool.Pool) *MailOutboundRepo { return &MailOutboundRepo{pool: pool} }

const ownMessage = `m.tenant_id = $1 AND m.author_user_id = $2 AND m.direction = 'outbound'`

func (r *MailOutboundRepo) ListDrafts(ctx context.Context, actor domain.Actor, limit, offset int) ([]*domain.MailMessage, int64, error) {
	return listMessages(ctx, r.pool, ownMessage+` AND m.status = 'draft'`, []any{actor.TenantID, actor.UserID}, limit, offset)
}

func (r *MailOutboundRepo) GetOwn(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.MailMessage, error) {
	m, err := getMessage(ctx, r.pool, ownMessage+` AND m.id = $3`, actor.TenantID, actor.UserID, id)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, nil
	}
	return m, err
}

func (r *MailOutboundRepo) Save(ctx context.Context, actor domain.Actor, write domain.OutboundWrite) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := saveOutbound(ctx, tx, actor, write); err != nil {
			return err
		}
		return replaceAttachments(ctx, tx, actor, write)
	})
}

func saveOutbound(ctx context.Context, tx pgx.Tx, actor domain.Actor, write domain.OutboundWrite) error {
	m := write.Message
	var status string
	var revision int64
	err := tx.QueryRow(ctx, `SELECT m.status, m.revision FROM mail_messages m WHERE `+ownMessage+` AND m.id = $3 FOR UPDATE`, actor.TenantID, actor.UserID, m.ID).Scan(&status, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		if write.ExpectedRevision != nil {
			return apperrors.ErrNotFound
		}
		_, err = tx.Exec(ctx, `INSERT INTO mail_messages (id, tenant_id, author_user_id, direction, status, mailbox_id, from_address, from_name,
				to_addresses, cc_addresses, subject, preview, body_text, message_id, in_reply_to, reference_ids, project_id, project_name, is_read)
			VALUES ($1,$2,$3,'outbound',$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,TRUE)`,
			m.ID, actor.TenantID, actor.UserID, m.Status, m.MailboxID, m.FromAddress, m.FromName, m.To, m.Cc, m.Subject, m.Preview, m.BodyText,
			m.MessageID, m.InReplyTo, m.References, m.ProjectID, m.ProjectName)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperrors.ErrConflict // Same id of somebody else or a parallel request.
		}
		if err != nil {
			return fmt.Errorf("mail_outbound_repo: insert: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("mail_outbound_repo: lock: %w", err)
	}
	if status != m.Status && !domain.CanTransition(status, m.Status) || status == m.Status && status != domain.MailDraft {
		return domain.ErrMailTransition
	}
	if write.ExpectedRevision != nil && *write.ExpectedRevision != revision {
		return domain.ErrMailRevision
	}
	_, err = tx.Exec(ctx, `UPDATE mail_messages m SET status=$4, status_code='', mailbox_id=$5, from_address=$6, from_name=$7, to_addresses=$8, cc_addresses=$9,
			subject=$10, preview=$11, body_text=$12, message_id=$13, in_reply_to=$14, reference_ids=$15, project_id=$16, project_name=$17,
			revision = m.revision + 1, updated_at = NOW()
		WHERE `+ownMessage+` AND m.id = $3`, actor.TenantID, actor.UserID, m.ID, m.Status, m.MailboxID, m.FromAddress, m.FromName, m.To, m.Cc,
		m.Subject, m.Preview, m.BodyText, m.MessageID, m.InReplyTo, m.References, m.ProjectID, m.ProjectName)
	if err != nil {
		return fmt.Errorf("mail_outbound_repo: update: %w", err)
	}
	return nil
}

func replaceAttachments(ctx context.Context, tx pgx.Tx, actor domain.Actor, write domain.OutboundWrite) error {
	id, keep := write.Message.ID, write.KeepAttachments
	if keep == nil {
		keep = []uuid.UUID{}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mail_attachments WHERE tenant_id = $1 AND message_id = $2 AND NOT id = ANY($3)`, actor.TenantID, id, keep); err != nil {
		return fmt.Errorf("mail_outbound_repo: remove attachments: %w", err)
	}
	var kept, next int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(position) + 1, 0) FROM mail_attachments WHERE tenant_id = $1 AND message_id = $2`, actor.TenantID, id).Scan(&kept, &next); err != nil {
		return fmt.Errorf("mail_outbound_repo: count attachments: %w", err)
	}
	// Forwarding copies attachments of another message the author may read.
	copied, err := tx.Exec(ctx, `INSERT INTO mail_attachments (tenant_id, message_id, position, filename, mime_type, size_bytes, data)
		SELECT $1, $4, $5::int + (ROW_NUMBER() OVER (ORDER BY a.position))::int - 1, a.filename, a.mime_type, a.size_bytes, a.data`+messageFrom+`
		JOIN mail_attachments a ON a.message_id = m.id AND a.tenant_id = m.tenant_id
		WHERE `+messageVisible+` AND a.id = ANY($3) AND a.message_id <> $4`, actor.TenantID, actor.UserID, keep, id, next)
	if err != nil {
		return fmt.Errorf("mail_outbound_repo: copy attachments: %w", err)
	}
	if kept+int(copied.RowsAffected()) != len(keep) {
		return apperrors.Wrap(apperrors.ErrNotFound, "Ein Anhang ist nicht mehr vorhanden.")
	}
	if err = insertAttachments(ctx, tx, actor.TenantID, id, next+int(copied.RowsAffected()), write.NewAttachments); err != nil {
		return err
	}
	var count int
	var size int64
	if err = tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(size_bytes), 0)::bigint FROM mail_attachments WHERE tenant_id = $1 AND message_id = $2`, actor.TenantID, id).Scan(&count, &size); err != nil {
		return fmt.Errorf("mail_outbound_repo: measure attachments: %w", err)
	}
	if count > domain.MaxMailAttachments || size > domain.MaxMailAttachmentBytes {
		return errAttachmentLimit
	}
	return nil
}

func (r *MailOutboundRepo) AttachmentData(ctx context.Context, actor domain.Actor, messageID uuid.UUID) ([]domain.MailAttachment, error) {
	rows, err := r.pool.Query(ctx, `SELECT a.id, a.filename, a.mime_type, a.size_bytes, a.data FROM mail_messages m
		JOIN mail_attachments a ON a.message_id = m.id AND a.tenant_id = m.tenant_id WHERE `+ownMessage+` AND m.id = $3 ORDER BY a.position`,
		actor.TenantID, actor.UserID, messageID)
	if err != nil {
		return nil, fmt.Errorf("mail_outbound_repo: attachment data: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (a domain.MailAttachment, err error) {
		err = row.Scan(&a.ID, &a.Filename, &a.MIMEType, &a.Size, &a.Data)
		return a, err
	})
}

func (r *MailOutboundRepo) Finish(ctx context.Context, actor domain.Actor, id uuid.UUID, outcome maildelivery.Outcome, status string) error {
	if !domain.CanTransition(domain.MailSending, status) {
		return domain.ErrMailTransition
	}
	tag, err := r.pool.Exec(ctx, `UPDATE mail_messages m SET status = $4::text, status_code = $5, sent_at = CASE WHEN $4::text = 'failed' THEN NULL ELSE NOW() END,
			revision = m.revision + 1, updated_at = NOW()
		WHERE `+ownMessage+` AND m.id = $3 AND m.status = 'sending'`, actor.TenantID, actor.UserID, id, status, outcome.Code)
	if err != nil {
		return fmt.Errorf("mail_outbound_repo: finish: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrMailTransition
	}
	return nil
}

func (r *MailOutboundRepo) DeleteDraft(ctx context.Context, actor domain.Actor, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM mail_messages m WHERE `+ownMessage+` AND m.id = $3 AND m.status = 'draft'`, actor.TenantID, actor.UserID, id)
	if err != nil {
		return fmt.Errorf("mail_outbound_repo: delete draft: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}
