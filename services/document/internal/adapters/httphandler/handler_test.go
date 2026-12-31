package httphandler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/document/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/document/internal/application"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// ---------------------------------------------------------------------------
// Test harness
// ---------------------------------------------------------------------------

type docHarness struct {
	router       http.Handler
	templateRepo *mockTemplateRepo
	documentRepo *mockDocumentRepo
	attachRepo   *mockAttachmentRepo
	photoRepo    *mockPhotoRepo
	userID       uuid.UUID
	tenantID     uuid.UUID
}

func newDocHarness() *docHarness {
	tplRepo := &mockTemplateRepo{}
	docRepo := &mockDocumentRepo{}
	attRepo := &mockAttachmentRepo{}
	photoRepo := &mockPhotoRepo{}
	logger := zerolog.Nop()

	tplSvc := application.NewTemplateService(tplRepo, logger)
	docSvc := application.NewDocumentService(docRepo, tplRepo, logger)
	attSvc := application.NewAttachmentService(attRepo, logger)
	renderer := application.NewTemplateRenderer(tplRepo, logger)

	tplHandler := httphandler.NewTemplateHandler(tplSvc, logger)
	docHandler := httphandler.NewDocumentHandler(docSvc, logger)
	attHandler := httphandler.NewAttachmentHandler(attSvc, logger)
	photoHandler := httphandler.NewPhotoHandler(application.NewPhotoService(photoRepo, logger), logger)
	renderHandler := httphandler.NewRenderHandler(renderer, logger)

	noop := func(next http.Handler) http.Handler { return next }
	healthFn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	router := httphandler.NewRouter(
		tplHandler, docHandler, attHandler, photoHandler, renderHandler,
		healthFn, healthFn,
		testutil.TestJWTMiddleware(),
		noop, noop, noop,
	)

	uid := uuid.New()
	tid := uuid.New()
	return &docHarness{
		router:       router,
		templateRepo: tplRepo,
		documentRepo: docRepo,
		attachRepo:   attRepo,
		photoRepo:    photoRepo,
		userID:       uid,
		tenantID:     tid,
	}
}

func (h *docHarness) doRequest(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// ---------------------------------------------------------------------------
// Document Templates
// ---------------------------------------------------------------------------

func TestListTemplates_OK(t *testing.T) {
	h := newDocHarness()
	h.templateRepo.listFn = func(_ context.Context, _ uuid.UUID) ([]*domain.DocumentTemplate, error) {
		return []*domain.DocumentTemplate{{ID: uuid.New(), Name: "Invoice"}}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/document-templates", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Invoice")
}

func TestListTemplates_Unauthorized(t *testing.T) {
	h := newDocHarness()
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/document-templates", nil)
	w := h.doRequest(req)
	testutil.AssertStatus(t, w, http.StatusUnauthorized)
}

func TestGetTemplate_OK(t *testing.T) {
	h := newDocHarness()

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/document-templates/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
}

func TestGetTemplate_NotFound(t *testing.T) {
	h := newDocHarness()
	h.templateRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.DocumentTemplate, error) {
		return nil, fmt.Errorf("template not found")
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/document-templates/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

func TestCreateTemplate_OK(t *testing.T) {
	h := newDocHarness()
	body := map[string]interface{}{
		"name":    "Quote Template",
		"type":    "quote",
		"content": "<html>{{.CustomerName}}</html>",
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/document-templates", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusCreated)
}

// ---------------------------------------------------------------------------
// Documents
// ---------------------------------------------------------------------------

func TestListDocuments_OK(t *testing.T) {
	h := newDocHarness()
	h.documentRepo.listFn = func(_ context.Context, _ uuid.UUID) ([]*domain.Document, error) {
		return []*domain.Document{{ID: uuid.New(), Title: "Invoice 2026-001"}}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/documents", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
	testutil.AssertBodyContains(t, w, "Invoice 2026-001")
}

func TestGetDocument_OK(t *testing.T) {
	h := newDocHarness()

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/documents/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
}

func TestGetDocument_NotFound(t *testing.T) {
	h := newDocHarness()
	h.documentRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.Document, error) {
		return nil, fmt.Errorf("document not found")
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/documents/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

func TestCreateDocument_OK(t *testing.T) {
	h := newDocHarness()
	body := map[string]interface{}{
		"title":           "Delivery Note",
		"type":            "delivery_note",
		"document_number": "LS-2026-001",
		"mime_type":       "application/pdf",
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/documents", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusCreated)
}

func TestCreateDocument_MissingDocumentNumber(t *testing.T) {
	h := newDocHarness()
	body := map[string]interface{}{
		"title": "Delivery Note",
		"type":  "delivery_note",
	}

	req := testutil.NewJSONRequest(http.MethodPost, "/api/v1/documents", body)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusBadRequest)
	testutil.AssertBodyContains(t, w, "Dokumentnummer ist erforderlich")
}

func TestDownloadDocument_OK(t *testing.T) {
	h := newDocHarness()
	h.documentRepo.getByIDFn = func(_ context.Context, id, tenantID uuid.UUID) (*domain.Document, error) {
		return &domain.Document{ID: id, TenantID: tenantID, DocumentNumber: "LS 2026/001", Content: "Lagerbeleg", MimeType: "text/plain; charset=utf-8"}, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/documents/"+uuid.New().String()+"/download", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)
	testutil.AssertStatus(t, w, http.StatusOK)
	if got := w.Header().Get("Content-Disposition"); got != `attachment; filename="LS-2026-001.txt"` {
		t.Fatalf("unexpected content disposition: %q", got)
	}
	if w.Body.String() != "Lagerbeleg" {
		t.Fatalf("unexpected body: %q", w.Body.String())
	}
}

func TestDownloadDocument_EmptyContent(t *testing.T) {
	h := newDocHarness()
	h.documentRepo.getByIDFn = func(_ context.Context, id, tenantID uuid.UUID) (*domain.Document, error) {
		return &domain.Document{ID: id, TenantID: tenantID, DocumentNumber: "LS-2026-002"}, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/documents/"+uuid.New().String()+"/download", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.doRequest(req), http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// Attachments
// ---------------------------------------------------------------------------

func TestListAttachments_OK(t *testing.T) {
	h := newDocHarness()
	refID := uuid.New()
	h.attachRepo.listByReferenceFn = func(_ context.Context, _, _ uuid.UUID, _ string) ([]*domain.Attachment, error) {
		return []*domain.Attachment{{ID: uuid.New(), FileName: "scan.pdf"}}, nil
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/attachments?reference_id="+refID.String()+"&reference_type=invoice", nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
}

func TestGetAttachment_OK(t *testing.T) {
	h := newDocHarness()

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/attachments/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusOK)
}

func TestGetAttachment_NotFound(t *testing.T) {
	h := newDocHarness()
	h.attachRepo.getByIDFn = func(_ context.Context, _, _ uuid.UUID) (*domain.Attachment, error) {
		return nil, fmt.Errorf("attachment not found")
	}

	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/attachments/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNotFound)
}

func TestDeleteAttachment_OK(t *testing.T) {
	h := newDocHarness()

	req := testutil.NewJSONRequest(http.MethodDelete, "/api/v1/attachments/"+uuid.New().String(), nil)
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	w := h.doRequest(req)

	testutil.AssertStatus(t, w, http.StatusNoContent)
}
