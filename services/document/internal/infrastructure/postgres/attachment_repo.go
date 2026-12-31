package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// attachmentSelect reads metadata only; file bytes are never part of lists.
const attachmentSelect = `
	SELECT a.id, a.tenant_id, a.reference_id, a.reference_type, a.file_name,
		COALESCE(a.file_size, 0), COALESCE(a.mime_type, ''), a.uploaded_by, a.created_at,
		COALESCE(c.sha256, ''), c.attachment_id IS NOT NULL, a.label
	FROM attachments a
	LEFT JOIN attachment_contents c ON c.attachment_id = a.id AND c.tenant_id = a.tenant_id`

// AttachmentRepo implements domain.AttachmentRepository using PostgreSQL.
type AttachmentRepo struct {
	pool *pgxpool.Pool
}

// NewAttachmentRepo creates a new AttachmentRepo.
func NewAttachmentRepo(pool *pgxpool.Pool) *AttachmentRepo {
	return &AttachmentRepo{pool: pool}
}

func attachmentFields(a *domain.Attachment) []any {
	return []any{
		&a.ID, &a.TenantID, &a.ReferenceID, &a.ReferenceType, &a.FileName,
		&a.FileSize, &a.MimeType, &a.UploadedBy, &a.CreatedAt,
		&a.SHA256, &a.HasContent, &a.Label,
	}
}

// scanAttachment scans a single metadata row.
func scanAttachment(row pgx.Row) (*domain.Attachment, error) {
	a := &domain.Attachment{}
	if err := row.Scan(attachmentFields(a)...); err != nil {
		return nil, err
	}
	return a, nil
}

// Create stores metadata and content together or not at all.
func (r *AttachmentRepo) Create(ctx context.Context, att *domain.Attachment, content []byte) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("attachment_repo: create begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = tx.QueryRow(ctx, `
		INSERT INTO attachments (
			id, tenant_id, reference_id, reference_type, file_name,
			file_size, mime_type, uploaded_by, label
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING created_at`,
		att.ID, att.TenantID, att.ReferenceID, att.ReferenceType, att.FileName,
		att.FileSize, att.MimeType, att.UploadedBy, att.Label,
	).Scan(&att.CreatedAt)
	if err != nil {
		return fmt.Errorf("attachment_repo: create: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO attachment_contents (attachment_id, tenant_id, content, sha256)
		VALUES ($1, $2, $3, $4)`, att.ID, att.TenantID, content, att.SHA256); err != nil {
		return fmt.Errorf("attachment_repo: create content: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("attachment_repo: create commit: %w", err)
	}
	return nil
}

// Content reads metadata and bytes of one file within a tenant scope.
func (r *AttachmentRepo) Content(ctx context.Context, id, tenantID uuid.UUID) (*domain.Attachment, []byte, error) {
	att, err := r.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, nil, err
	}
	var content []byte
	err = r.pool.QueryRow(ctx,
		`SELECT content FROM attachment_contents WHERE attachment_id = $1 AND tenant_id = $2`,
		id, tenantID,
	).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, domain.ErrAttachmentNoContent
	}
	if err != nil {
		return nil, nil, fmt.Errorf("attachment_repo: content: %w", err)
	}
	return att, content, nil
}

// DocumentExists reports whether the tenant owns the document.
func (r *AttachmentRepo) DocumentExists(ctx context.Context, id, tenantID uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM documents WHERE id = $1 AND tenant_id = $2)`, id, tenantID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("attachment_repo: document_exists: %w", err)
	}
	return exists, nil
}

// GetByID retrieves an attachment by its primary key within a tenant scope.
func (r *AttachmentRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Attachment, error) {
	query := attachmentSelect + ` WHERE a.id = $1 AND a.tenant_id = $2`
	a, err := scanAttachment(r.pool.QueryRow(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("attachment_repo: get_by_id: %w", err)
	}
	return a, nil
}

// ListByReference returns all attachments for a given reference within a tenant scope.
func (r *AttachmentRepo) ListByReference(
	ctx context.Context,
	tenantID uuid.UUID,
	referenceID uuid.UUID,
	referenceType string,
) ([]*domain.Attachment, error) {
	query := attachmentSelect + `
		WHERE a.tenant_id = $1 AND a.reference_id = $2 AND a.reference_type = $3
		ORDER BY a.created_at DESC, a.id DESC`

	rows, err := r.pool.Query(ctx, query, tenantID, referenceID, referenceType)
	if err != nil {
		return nil, fmt.Errorf("attachment_repo: list_by_reference query: %w", err)
	}
	defer rows.Close()

	items := make([]*domain.Attachment, 0)
	for rows.Next() {
		a, scanErr := scanAttachment(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("attachment_repo: list_by_reference scan: %w", scanErr)
		}
		items = append(items, a)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("attachment_repo: list_by_reference rows: %w", err)
	}
	return items, nil
}

// Delete removes an attachment by its primary key within a tenant scope.
func (r *AttachmentRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM attachments WHERE id = $1 AND tenant_id = $2`,
		id, tenantID,
	)
	if err != nil {
		return fmt.Errorf("attachment_repo: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// Ensure interface compliance at compile time.
var _ domain.AttachmentRepository = (*AttachmentRepo)(nil)
