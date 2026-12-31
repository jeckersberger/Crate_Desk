package httphandler_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

var pdfBytes = []byte("%PDF-1.7\nInhalt")

func uploadRequest(t *testing.T, h *docHarness, role, name string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("reference_id", uuid.NewString())
	_ = form.WriteField("reference_type", "document")
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/attachments", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", role)
}

func TestUploadAttachmentStoresContent(t *testing.T) {
	h := newDocHarness()
	var stored []byte
	var saved *domain.Attachment
	h.attachRepo.createFn = func(_ context.Context, att *domain.Attachment, content []byte) error {
		saved, stored = att, content
		return nil
	}
	w := h.doRequest(uploadRequest(t, h, "user", "Prüfbericht.pdf", pdfBytes))
	testutil.AssertStatus(t, w, http.StatusCreated)
	if !bytes.Equal(stored, pdfBytes) || saved.TenantID != h.tenantID || saved.MimeType != "application/pdf" || saved.FileName != "Prüfbericht.pdf" {
		t.Fatalf("unexpected attachment %+v (%d bytes)", saved, len(stored))
	}
}

func TestUploadAttachmentRejections(t *testing.T) {
	large := append([]byte("%PDF-"), bytes.Repeat([]byte{'x'}, domain.MaxAttachmentSize)...)
	for _, tc := range []struct {
		name, role, file string
		content          []byte
		status           int
	}{
		{"viewer", "viewer", "a.pdf", pdfBytes, http.StatusForbidden},
		{"empty", "admin", "a.pdf", nil, http.StatusBadRequest},
		{"disguised html", "admin", "a.pdf", []byte("<html><script>1</script>"), http.StatusUnsupportedMediaType},
		{"html extension", "admin", "a.html", []byte("<html>"), http.StatusUnsupportedMediaType},
		{"too large", "admin", "a.pdf", large, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newDocHarness()
			h.attachRepo.createFn = func(context.Context, *domain.Attachment, []byte) error {
				t.Error("rejected file must not be stored")
				return nil
			}
			testutil.AssertStatus(t, h.doRequest(uploadRequest(t, h, tc.role, tc.file, tc.content)), tc.status)
		})
	}
}

func TestUploadAcceptsFileAtLimitOnlyOnUploadRoute(t *testing.T) {
	h := newDocHarness()
	full := append([]byte("%PDF-"), bytes.Repeat([]byte{'x'}, domain.MaxAttachmentSize-5)...)
	testutil.AssertStatus(t, h.doRequest(uploadRequest(t, h, "admin", "voll.pdf", full)), http.StatusCreated)

	body := `{"title":"x","type":"other","document_number":"1","content":"` + strings.Repeat("x", 2<<20) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/documents", strings.NewReader(body))
	req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")
	testutil.AssertStatus(t, h.doRequest(req), http.StatusBadRequest)
}

func TestUploadRejectsForeignDocument(t *testing.T) {
	h := newDocHarness()
	h.attachRepo.documentMissing = true
	testutil.AssertStatus(t, h.doRequest(uploadRequest(t, h, "admin", "a.pdf", pdfBytes)), http.StatusNotFound)
}

func TestDownloadAttachmentHeaders(t *testing.T) {
	h := newDocHarness()
	h.attachRepo.contentFn = func(_ context.Context, id, tenantID uuid.UUID) (*domain.Attachment, []byte, error) {
		if tenantID != h.tenantID {
			t.Errorf("wrong tenant %s", tenantID)
		}
		return &domain.Attachment{ID: id, FileName: "Prüf \"bericht\".pdf", MimeType: "application/pdf"}, pdfBytes, nil
	}
	req := testutil.NewJSONRequest(http.MethodGet, "/api/v1/attachments/"+uuid.NewString()+"/download", nil)
	w := h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "viewer"))
	testutil.AssertStatus(t, w, http.StatusOK)
	disposition := w.Header().Get("Content-Disposition")
	if !strings.HasPrefix(disposition, "attachment;") || !strings.Contains(disposition, "filename*=UTF-8''Pr%C3%BCf%20%22bericht%22.pdf") {
		t.Fatalf("unexpected disposition %q", disposition)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(w.Body.Bytes(), pdfBytes) {
		t.Fatalf("unexpected response %v", w.Header())
	}
}
