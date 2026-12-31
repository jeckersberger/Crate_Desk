package httphandler_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock: DocumentTemplateRepository
// ---------------------------------------------------------------------------

type mockTemplateRepo struct {
	createFn    func(ctx context.Context, tpl *domain.DocumentTemplate) error
	getByIDFn   func(ctx context.Context, id, tenantID uuid.UUID) (*domain.DocumentTemplate, error)
	getByTypeFn func(ctx context.Context, tenantID uuid.UUID, tplType string) (*domain.DocumentTemplate, error)
	listFn      func(ctx context.Context, tenantID uuid.UUID) ([]*domain.DocumentTemplate, error)
	updateFn    func(ctx context.Context, tpl *domain.DocumentTemplate) error
}

func (m *mockTemplateRepo) Create(ctx context.Context, tpl *domain.DocumentTemplate) error {
	if m.createFn != nil {
		return m.createFn(ctx, tpl)
	}
	return nil
}

func (m *mockTemplateRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.DocumentTemplate, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.DocumentTemplate{ID: id, TenantID: tenantID, Name: "Invoice Template"}, nil
}

func (m *mockTemplateRepo) GetByType(ctx context.Context, tenantID uuid.UUID, tplType string) (*domain.DocumentTemplate, error) {
	if m.getByTypeFn != nil {
		return m.getByTypeFn(ctx, tenantID, tplType)
	}
	return &domain.DocumentTemplate{ID: uuid.New(), TenantID: tenantID, Type: tplType, Name: "Default"}, nil
}

func (m *mockTemplateRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.DocumentTemplate, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return []*domain.DocumentTemplate{}, nil
}

func (m *mockTemplateRepo) Update(ctx context.Context, tpl *domain.DocumentTemplate) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, tpl)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Mock: DocumentRepository
// ---------------------------------------------------------------------------

type mockDocumentRepo struct {
	updateFn  func(ctx context.Context, doc *domain.Document) error
	createFn  func(ctx context.Context, doc *domain.Document) error
	getByIDFn func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Document, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Document, error)
}

func (m *mockDocumentRepo) Create(ctx context.Context, doc *domain.Document) error {
	if m.createFn != nil {
		return m.createFn(ctx, doc)
	}
	return nil
}

func (m *mockDocumentRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Document, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Document{ID: id, TenantID: tenantID, Title: "Invoice"}, nil
}

func (m *mockDocumentRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Document, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return []*domain.Document{}, nil
}

// ---------------------------------------------------------------------------
// Mock: AttachmentRepository
// ---------------------------------------------------------------------------

type mockAttachmentRepo struct {
	createFn          func(ctx context.Context, att *domain.Attachment, content []byte) error
	contentFn         func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Attachment, []byte, error)
	documentMissing   bool
	getByIDFn         func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Attachment, error)
	listByReferenceFn func(ctx context.Context, tenantID, referenceID uuid.UUID, referenceType string) ([]*domain.Attachment, error)
	deleteFn          func(ctx context.Context, id, tenantID uuid.UUID) error
}

func (m *mockAttachmentRepo) Create(ctx context.Context, att *domain.Attachment, content []byte) error {
	if m.createFn != nil {
		return m.createFn(ctx, att, content)
	}
	return nil
}

func (m *mockAttachmentRepo) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.Attachment, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Attachment{ID: id, TenantID: tenantID, FileName: "photo.jpg"}, nil
}

func (m *mockAttachmentRepo) ListByReference(ctx context.Context, tenantID, referenceID uuid.UUID, referenceType string) ([]*domain.Attachment, error) {
	if m.listByReferenceFn != nil {
		return m.listByReferenceFn(ctx, tenantID, referenceID, referenceType)
	}
	return []*domain.Attachment{}, nil
}

func (m *mockAttachmentRepo) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

func (m *mockAttachmentRepo) Content(ctx context.Context, id, tenantID uuid.UUID) (*domain.Attachment, []byte, error) {
	if m.contentFn != nil {
		return m.contentFn(ctx, id, tenantID)
	}
	return nil, nil, domain.ErrAttachmentNoContent
}

func (m *mockAttachmentRepo) DocumentExists(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return !m.documentMissing, nil
}

func (m *mockDocumentRepo) UpdateDraft(ctx context.Context, doc *domain.Document) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, doc)
	}
	return nil
}

func (m *mockDocumentRepo) ChangeStatus(_ context.Context, id, tenantID uuid.UUID, _, to string) (*domain.Document, error) {
	return &domain.Document{ID: id, TenantID: tenantID, Status: to}, nil
}
