package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

func isDuplicateNumber(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "idx_documents_tenant_number"
}

// UpdateDraft stores editable fields while the document is still a draft.
func (r *DocumentRepo) UpdateDraft(ctx context.Context, doc *domain.Document) error {
	err := r.pool.QueryRow(ctx, `
		UPDATE documents SET template_id = $3, document_number = $4, type = $5, title = $6,
			reference_id = $7, reference_type = $8, content = $9, file_size = $10, mime_type = $11,
			updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND status = 'draft'
		RETURNING updated_at`,
		doc.ID, doc.TenantID, doc.TemplateID, doc.DocumentNumber, doc.Type, doc.Title,
		doc.ReferenceID, nilIfEmpty(doc.ReferenceType), nilIfEmpty(doc.Content), doc.FileSize, nilIfEmpty(doc.MimeType),
	).Scan(&doc.UpdatedAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return domain.ErrDocumentNotEditable
	case isDuplicateNumber(err):
		return domain.ErrDocumentNumberTaken
	case err != nil:
		return fmt.Errorf("document_repo: update_draft: %w", err)
	}
	return nil
}

// ChangeStatus is a compare-and-set, so concurrent changes cannot skip a step.
func (r *DocumentRepo) ChangeStatus(ctx context.Context, id, tenantID uuid.UUID, from, to string) (*domain.Document, error) {
	query := fmt.Sprintf(`
		UPDATE documents SET status = $4, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND status = $3 RETURNING %s`, documentColumns)
	doc, err := scanDocument(r.pool.QueryRow(ctx, query, id, tenantID, from, to))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrDocumentChanged
	}
	if err != nil {
		return nil, fmt.Errorf("document_repo: change_status: %w", err)
	}
	return doc, nil
}
