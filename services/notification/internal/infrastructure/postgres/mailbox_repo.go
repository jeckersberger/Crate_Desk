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
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

var errMailboxExists = apperrors.New("MAILBOX_EXISTS", "Für diese E-Mail-Adresse gibt es bereits ein Postfach.", http.StatusConflict)

const mailboxColumns = `id, tenant_id, owner_user_id, created_by, type, label, email, sender_name,
	imap_host, imap_port, imap_tls_mode, smtp_host, smtp_port, smtp_tls_mode, username, sealed_password,
	sync_generation, uid_validity, last_uid, last_sync_at, sync_error, sync_failures, created_at, updated_at`

// mailboxVisible limits rows to shared mailboxes and the caller's own ones.
const mailboxVisible = `tenant_id = $1 AND (type <> 'personal' OR owner_user_id = $2)`

type MailboxRepo struct{ pool *pgxpool.Pool }

func NewMailboxRepo(pool *pgxpool.Pool) *MailboxRepo { return &MailboxRepo{pool: pool} }

func scanMailbox(row pgx.Row) (*domain.Mailbox, error) {
	m := &domain.Mailbox{}
	err := row.Scan(&m.ID, &m.TenantID, &m.OwnerUserID, &m.CreatedBy, &m.Type, &m.Label, &m.Email, &m.SenderName,
		&m.IMAPHost, &m.IMAPPort, &m.IMAPTLSMode, &m.SMTPHost, &m.SMTPPort, &m.SMTPTLSMode, &m.Username, &m.SealedPassword,
		&m.SyncGeneration, &m.UIDValidity, &m.LastUID, &m.LastSyncAt, &m.SyncError, &m.SyncFailures, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (r *MailboxRepo) List(ctx context.Context, actor domain.Actor) ([]*domain.Mailbox, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+mailboxColumns+` FROM mail_mailboxes
		WHERE `+mailboxVisible+` AND deleted_at IS NULL ORDER BY type = 'personal', label, email`, actor.TenantID, actor.UserID)
	if err != nil {
		return nil, fmt.Errorf("mailbox_repo: list: %w", err)
	}
	defer rows.Close()
	items := []*domain.Mailbox{}
	for rows.Next() {
		m, scanErr := scanMailbox(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("mailbox_repo: scan: %w", scanErr)
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

func (r *MailboxRepo) Get(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.Mailbox, error) {
	m, err := scanMailbox(r.pool.QueryRow(ctx, `SELECT `+mailboxColumns+` FROM mail_mailboxes
		WHERE `+mailboxVisible+` AND id = $3 AND deleted_at IS NULL`, actor.TenantID, actor.UserID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mailbox_repo: get: %w", err)
	}
	return m, nil
}

func (r *MailboxRepo) Create(ctx context.Context, m *domain.Mailbox, seal func(id uuid.UUID) ([]byte, error)) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if m.Type != domain.MailboxPersonal {
			reactivated, err := reactivateMailbox(ctx, tx, m, seal)
			if err != nil || reactivated {
				return err
			}
		}
		m.ID = uuid.New()
		sealed, err := seal(m.ID)
		if err != nil {
			return err
		}
		created, err := scanMailbox(tx.QueryRow(ctx, `INSERT INTO mail_mailboxes
			(id, tenant_id, owner_user_id, created_by, type, label, email, sender_name, imap_host, imap_port, imap_tls_mode,
			 smtp_host, smtp_port, smtp_tls_mode, username, sealed_password)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING `+mailboxColumns,
			m.ID, m.TenantID, m.OwnerUserID, m.CreatedBy, m.Type, m.Label, m.Email, m.SenderName, m.IMAPHost, m.IMAPPort, m.IMAPTLSMode,
			m.SMTPHost, m.SMTPPort, m.SMTPTLSMode, m.Username, sealed))
		if err != nil {
			return mailboxWriteError(err)
		}
		*m = *created
		return nil
	})
}

// reactivateMailbox reuses a removed shared mailbox with the same address, so
// that its stored messages are continued instead of imported a second time.
func reactivateMailbox(ctx context.Context, tx pgx.Tx, m *domain.Mailbox, seal func(id uuid.UUID) ([]byte, error)) (bool, error) {
	var removed bool
	var previous domain.MailboxSettings
	err := tx.QueryRow(ctx, `SELECT id, deleted_at IS NOT NULL, imap_host, imap_port, username FROM mail_mailboxes
		WHERE tenant_id = $1 AND lower(email) = lower($2) AND type <> 'personal' FOR UPDATE`, m.TenantID, m.Email).
		Scan(&m.ID, &removed, &previous.IMAPHost, &previous.IMAPPort, &previous.Username)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("mailbox_repo: find removed: %w", err)
	}
	if !removed {
		return false, errMailboxExists
	}
	if m.SealedPassword, err = seal(m.ID); err != nil {
		return false, err
	}
	return true, updateMailbox(ctx, tx, m, previous.ChangesSource(m.MailboxSettings))
}

func (r *MailboxRepo) Update(ctx context.Context, m *domain.Mailbox, newSource bool) error {
	return updateMailbox(ctx, r.pool, m, newSource)
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func updateMailbox(ctx context.Context, db queryRower, m *domain.Mailbox, newSource bool) error {
	updated, err := scanMailbox(db.QueryRow(ctx, `UPDATE mail_mailboxes SET
			type=$3, label=$4, email=$5, sender_name=$6, imap_host=$7, imap_port=$8, imap_tls_mode=$9,
			smtp_host=$10, smtp_port=$11, smtp_tls_mode=$12, username=$13, sealed_password=$14,
			sync_generation = sync_generation + CASE WHEN $15 THEN 1 ELSE 0 END,
			uid_validity = CASE WHEN $15 THEN 0 ELSE uid_validity END,
			last_uid = CASE WHEN $15 THEN 0 ELSE last_uid END,
			last_sync_at = CASE WHEN $15 THEN NULL ELSE last_sync_at END,
			sync_error = '', sync_failures = 0, sync_lease_until = NULL, next_sync_at = NOW(),
			deleted_at = NULL, updated_at = clock_timestamp()
		WHERE tenant_id = $1 AND id = $2 RETURNING `+mailboxColumns,
		m.TenantID, m.ID, m.Type, m.Label, m.Email, m.SenderName, m.IMAPHost, m.IMAPPort, m.IMAPTLSMode,
		m.SMTPHost, m.SMTPPort, m.SMTPTLSMode, m.Username, m.SealedPassword, newSource))
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	if err != nil {
		return mailboxWriteError(err)
	}
	*m = *updated
	return nil
}

func (r *MailboxRepo) Remove(ctx context.Context, actor domain.Actor, m *domain.Mailbox) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mail_messages SET mailbox_id = NULL WHERE tenant_id = $1 AND mailbox_id = $2 AND status = 'draft'`, actor.TenantID, m.ID); err != nil {
			return fmt.Errorf("mailbox_repo: release drafts: %w", err)
		}
		query := `UPDATE mail_mailboxes SET deleted_at = NOW(), sealed_password = NULL, sync_lease_until = NULL, sync_error = '', updated_at = clock_timestamp()
			WHERE ` + mailboxVisible + ` AND id = $3 AND deleted_at IS NULL`
		if m.Type == domain.MailboxPersonal {
			query = `DELETE FROM mail_mailboxes WHERE ` + mailboxVisible + ` AND id = $3`
		}
		tag, err := tx.Exec(ctx, query, actor.TenantID, actor.UserID, m.ID)
		if err != nil {
			return fmt.Errorf("mailbox_repo: remove: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return apperrors.ErrNotFound
		}
		return nil
	})
}

func mailboxWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errMailboxExists
	}
	return fmt.Errorf("mailbox_repo: write: %w", err)
}
