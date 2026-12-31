package application

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock repositories
// ---------------------------------------------------------------------------

type mockTemplateRepo struct {
	createFn    func(ctx context.Context, tpl *domain.DocumentTemplate) error
	getByIDFn   func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.DocumentTemplate, error)
	getByTypeFn func(ctx context.Context, tenantID uuid.UUID, templateType string) (*domain.DocumentTemplate, error)
	listFn      func(ctx context.Context, tenantID uuid.UUID) ([]*domain.DocumentTemplate, error)
	updateFn    func(ctx context.Context, tpl *domain.DocumentTemplate) error
}

func (m *mockTemplateRepo) Create(ctx context.Context, tpl *domain.DocumentTemplate) error {
	if m.createFn != nil {
		return m.createFn(ctx, tpl)
	}
	return nil
}
func (m *mockTemplateRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.DocumentTemplate, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.DocumentTemplate{ID: id, TenantID: tenantID, Name: "Test"}, nil
}
func (m *mockTemplateRepo) GetByType(ctx context.Context, tenantID uuid.UUID, templateType string) (*domain.DocumentTemplate, error) {
	if m.getByTypeFn != nil {
		return m.getByTypeFn(ctx, tenantID, templateType)
	}
	return &domain.DocumentTemplate{}, nil
}
func (m *mockTemplateRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.DocumentTemplate, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}
func (m *mockTemplateRepo) Update(ctx context.Context, tpl *domain.DocumentTemplate) error {
	if m.updateFn != nil {
		return m.updateFn(ctx, tpl)
	}
	return nil
}

type mockDocumentRepo struct {
	updateFn  func(ctx context.Context, doc *domain.Document) error
	createFn  func(ctx context.Context, doc *domain.Document) error
	getByIDFn func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Document, error)
	listFn    func(ctx context.Context, tenantID uuid.UUID) ([]*domain.Document, error)
}

func (m *mockDocumentRepo) Create(ctx context.Context, doc *domain.Document) error {
	if m.createFn != nil {
		return m.createFn(ctx, doc)
	}
	return nil
}
func (m *mockDocumentRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Document, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Document{ID: id, TenantID: tenantID}, nil
}
func (m *mockDocumentRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.Document, error) {
	if m.listFn != nil {
		return m.listFn(ctx, tenantID)
	}
	return nil, nil
}

type mockAttachmentRepo struct {
	createFn          func(ctx context.Context, att *domain.Attachment, content []byte) error
	contentFn         func(ctx context.Context, id, tenantID uuid.UUID) (*domain.Attachment, []byte, error)
	documentMissing   bool
	getByIDFn         func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Attachment, error)
	listByReferenceFn func(ctx context.Context, tenantID uuid.UUID, referenceID uuid.UUID, referenceType string) ([]*domain.Attachment, error)
	deleteFn          func(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}

func (m *mockAttachmentRepo) Create(ctx context.Context, att *domain.Attachment, content []byte) error {
	if m.createFn != nil {
		return m.createFn(ctx, att, content)
	}
	return nil
}
func (m *mockAttachmentRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Attachment, error) {
	if m.getByIDFn != nil {
		return m.getByIDFn(ctx, id, tenantID)
	}
	return &domain.Attachment{ID: id, TenantID: tenantID}, nil
}
func (m *mockAttachmentRepo) ListByReference(ctx context.Context, tenantID uuid.UUID, referenceID uuid.UUID, referenceType string) ([]*domain.Attachment, error) {
	if m.listByReferenceFn != nil {
		return m.listByReferenceFn(ctx, tenantID, referenceID, referenceType)
	}
	return nil, nil
}
func (m *mockAttachmentRepo) Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id, tenantID)
	}
	return nil
}

var (
	docTenantID = uuid.New()
	docCtx      = context.Background()
)

func TestTemplateService_Create_Success(t *testing.T) {
	svc := NewTemplateService(&mockTemplateRepo{}, zerolog.Nop())
	tpl, err := svc.Create(docCtx, docTenantID, CreateTemplateRequest{Name: "Invoice", Type: "invoice"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if tpl.Name != "Invoice" {
		t.Errorf("expected name 'Invoice', got %q", tpl.Name)
	}
}

func TestTemplateService_Create_EmptyName(t *testing.T) {
	svc := NewTemplateService(&mockTemplateRepo{}, zerolog.Nop())
	_, err := svc.Create(docCtx, docTenantID, CreateTemplateRequest{Type: "invoice"})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestTemplateService_Create_EmptyType(t *testing.T) {
	svc := NewTemplateService(&mockTemplateRepo{}, zerolog.Nop())
	_, err := svc.Create(docCtx, docTenantID, CreateTemplateRequest{Name: "Invoice"})
	if err == nil {
		t.Fatal("expected error for empty type")
	}
}

func TestDocumentService_Create_Success(t *testing.T) {
	svc := NewDocumentService(&mockDocumentRepo{}, &mockTemplateRepo{}, zerolog.Nop())
	userID := uuid.New()
	doc, err := svc.Create(docCtx, docTenantID, &userID, CreateDocumentRequest{Title: "Invoice 001", Type: "invoice", DocumentNumber: "RE-001"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if doc.Title != "Invoice 001" {
		t.Errorf("expected title 'Invoice 001', got %q", doc.Title)
	}
}

func TestDocumentService_Create_EmptyTitle(t *testing.T) {
	svc := NewDocumentService(&mockDocumentRepo{}, &mockTemplateRepo{}, zerolog.Nop())
	userID := uuid.New()
	_, err := svc.Create(docCtx, docTenantID, &userID, CreateDocumentRequest{Type: "invoice"})
	if err == nil {
		t.Fatal("expected error for empty title")
	}
}

func TestAttachmentService_Create_Success(t *testing.T) {
	svc := NewAttachmentService(&mockAttachmentRepo{}, zerolog.Nop())
	userID := uuid.New()
	att, err := svc.Create(docCtx, docTenantID, &userID, CreateAttachmentRequest{
		ReferenceID:   uuid.New(),
		ReferenceType: "project",
		FileName:      "photo.jpg",
		Content:       []byte("\xff\xd8\xff\xe0 bild"),
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if att.FileName != "photo.jpg" {
		t.Errorf("expected file_name 'photo.jpg', got %q", att.FileName)
	}
}

func TestAttachmentService_Create_MissingFileName(t *testing.T) {
	svc := NewAttachmentService(&mockAttachmentRepo{}, zerolog.Nop())
	userID := uuid.New()
	_, err := svc.Create(docCtx, docTenantID, &userID, CreateAttachmentRequest{
		ReferenceID:   uuid.New(),
		ReferenceType: "project",
		Content:       []byte("x"),
	})
	if err == nil {
		t.Fatal("expected error for missing file_name")
	}
}

func TestAttachmentService_Create_MissingReference(t *testing.T) {
	svc := NewAttachmentService(&mockAttachmentRepo{}, zerolog.Nop())
	userID := uuid.New()
	_, err := svc.Create(docCtx, docTenantID, &userID, CreateAttachmentRequest{
		FileName: "photo.jpg",
		Content:  []byte("x"),
	})
	if err == nil {
		t.Fatal("expected error for missing reference")
	}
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
