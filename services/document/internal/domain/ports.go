package domain

import (
	"context"

	"github.com/google/uuid"
)

// DocumentTemplateRepository defines persistence operations for DocumentTemplate aggregates.
type DocumentTemplateRepository interface {
	Create(ctx context.Context, tpl *DocumentTemplate) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*DocumentTemplate, error)
	GetByType(ctx context.Context, tenantID uuid.UUID, templateType string) (*DocumentTemplate, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*DocumentTemplate, error)
	Update(ctx context.Context, tpl *DocumentTemplate) error
}

// DocumentRepository defines persistence operations for Document aggregates.
type DocumentRepository interface {
	Create(ctx context.Context, doc *Document) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Document, error)
	List(ctx context.Context, tenantID uuid.UUID) ([]*Document, error)
	// UpdateDraft stores the content of a document that is still a draft.
	UpdateDraft(ctx context.Context, doc *Document) error
	// ChangeStatus moves the document only if it still has the status from.
	ChangeStatus(ctx context.Context, id, tenantID uuid.UUID, from, to string) (*Document, error)
}

// AttachmentRepository defines persistence operations for Attachment aggregates.
type AttachmentRepository interface {
	// Create stores metadata and file content in one transaction.
	Create(ctx context.Context, att *Attachment, content []byte) error
	// Content returns metadata and bytes of a stored file.
	Content(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Attachment, []byte, error)
	// DocumentExists reports whether the tenant owns the referenced document.
	DocumentExists(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (bool, error)
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Attachment, error)
	ListByReference(ctx context.Context, tenantID uuid.UUID, referenceID uuid.UUID, referenceType string) ([]*Attachment, error)
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}
