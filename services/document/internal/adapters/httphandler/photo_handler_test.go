package httphandler_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/document/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/document/internal/application"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// mockPhotoRepo knows one photo of one tenant.
type mockPhotoRepo struct {
	calls     []string
	tenant    uuid.UUID
	saved     *domain.Photo
	images    domain.PhotoImages
	equipment []uuid.UUID
}

func (m *mockPhotoRepo) seen(call string, tenant uuid.UUID) {
	m.calls, m.tenant = append(m.calls, call), tenant
}
func (m *mockPhotoRepo) Create(_ context.Context, photo *domain.Photo, images domain.PhotoImages) error {
	m.seen("create", photo.TenantID)
	m.saved, m.images = photo, images
	return nil
}
func (m *mockPhotoRepo) List(_ context.Context, tenant uuid.UUID, _ domain.PhotoReference) ([]domain.Photo, error) {
	m.seen("list", tenant)
	return []domain.Photo{}, nil
}
func (m *mockPhotoRepo) Covers(_ context.Context, tenant uuid.UUID, equipment, _ []uuid.UUID) ([]domain.PhotoCover, error) {
	m.seen("covers", tenant)
	m.equipment = equipment
	return []domain.PhotoCover{}, nil
}
func (m *mockPhotoRepo) Image(_ context.Context, tenant, _ uuid.UUID, thumbnail bool) ([]byte, error) {
	m.seen("image", tenant)
	if m.saved == nil || m.saved.TenantID != tenant {
		return nil, apperrors.ErrNotFound
	}
	if thumbnail {
		return m.images.Thumbnail, nil
	}
	return m.images.Large, nil
}
func (m *mockPhotoRepo) Reorder(_ context.Context, tenant uuid.UUID, _ domain.PhotoReference, _ []uuid.UUID) ([]domain.Photo, error) {
	m.seen("reorder", tenant)
	return []domain.Photo{}, nil
}
func (m *mockPhotoRepo) SetShopVisible(_ context.Context, tenant, id uuid.UUID, visible bool) (*domain.Photo, error) {
	m.seen("shop", tenant)
	return &domain.Photo{ID: id, ShopVisible: visible}, nil
}
func (m *mockPhotoRepo) Delete(_ context.Context, tenant, _ uuid.UUID) error {
	m.seen("delete", tenant)
	return nil
}

func (m *mockPhotoRepo) ShopPhotos(_ context.Context, tenant uuid.UUID, equipment, _ []uuid.UUID) ([]domain.ShopPhoto, error) {
	m.seen("shop photos", tenant)
	m.equipment = equipment
	return []domain.ShopPhoto{}, nil
}
func (m *mockPhotoRepo) ShopImage(_ context.Context, tenant, _ uuid.UUID, _ bool) ([]byte, error) {
	m.seen("shop image", tenant)
	return []byte("jpeg"), nil
}

const shopCredential = "test-only-credential-with-32-chars!!"

func TestShopPhotosNeedTheCredentialOrAManager(t *testing.T) {
	repo, tenant := &mockPhotoRepo{}, uuid.New()
	router := chi.NewRouter()
	httphandler.NewPhotoHandler(application.NewPhotoService(repo, zerolog.Nop()), zerolog.Nop()).RegisterShop(router, testutil.TestJWTMiddleware(), shopCredential)
	call := func(path, credential, role string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Service-Credential", credential)
		if role != "" {
			req = testutil.WithAuth(req, uuid.New(), tenant, "a@example.test", role)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res.Code
	}
	inner, image := "/internal/v1/shop/photos?tenant_id="+tenant.String(), "/internal/v1/shop/photos/"+uuid.NewString()+"/large?tenant_id="+tenant.String()
	for _, step := range []struct {
		path, credential, role string
		want                   int
	}{
		{inner, "", "admin", 401}, {image, "wrong", "admin", 401}, {inner, shopCredential, "", 200}, {image, shopCredential, "", 200},
		{"/internal/v1/shop/photos", shopCredential, "", 400}, {strings.Replace(image, "large", "original", 1), shopCredential, "", 404},
		{"/api/v1/photos/shop", shopCredential, "", 401}, {"/api/v1/photos/shop", "", "user", 403}, {"/api/v1/photos/shop", "", "manager", 200},
	} {
		if code := call(step.path, step.credential, step.role); code != step.want {
			t.Fatalf("%+v: %d", step, code)
		}
	}
	if repo.tenant != tenant || len(repo.calls) != 3 {
		t.Fatalf("%+v", repo)
	}
}

func photoUpload(t *testing.T, h *docHarness, role, referenceType string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("reference_id", uuid.NewString())
	_ = form.WriteField("reference_type", referenceType)
	part, err := form.CreateFormFile("file", "foto.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/photos", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	if role == "" {
		return req
	}
	return testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", role)
}

func photoPNG(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, 64, 48))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestPhotoRoles(t *testing.T) {
	reference := `{"reference_type":"equipment","reference_id":"` + uuid.NewString() + `","photo_ids":[]}`
	path := "/api/v1/photos/" + uuid.NewString()
	for role, allowed := range map[string]string{"": "", "viewer": "read", "user": "read add", "manager": "read add change", "admin": "read add change"} {
		h := newDocHarness()
		send := func(method, target, body string) int {
			req := httptest.NewRequest(method, target, strings.NewReader(body))
			if role != "" {
				req = testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", role)
			}
			return h.doRequest(req).Code
		}
		denied := http.StatusForbidden
		if role == "" {
			denied = http.StatusUnauthorized
		}
		check := func(kind string, got, success int) {
			t.Helper()
			want := denied
			if strings.Contains(allowed, kind) {
				want = success
			}
			if got != want {
				t.Errorf("%q %s: %d, want %d", role, kind, got, want)
			}
		}
		check("read", send("GET", "/api/v1/photos?reference_type=equipment&reference_id="+uuid.NewString(), ""), 200)
		check("read", send("GET", "/api/v1/photos/covers?equipment="+uuid.NewString()+","+uuid.NewString(), ""), 200)
		check("add", h.doRequest(photoUpload(t, h, role, "equipment", photoPNG(t))).Code, 201)
		check("change", send("PUT", "/api/v1/photos/order", reference), 200)
		check("change", send("PATCH", path, `{"shop_visible":true}`), 200)
		check("change", send("DELETE", path, ""), 204)
		if role == "user" && !slices.Equal(h.photoRepo.calls, []string{"list", "covers", "create"}) {
			t.Errorf("user reached %v", h.photoRepo.calls)
		}
		if len(h.photoRepo.calls) > 0 && h.photoRepo.tenant != h.tenantID {
			t.Errorf("%s: wrong tenant", role)
		}
	}
}

func TestPhotoUploadAndImageHeaders(t *testing.T) {
	h := newDocHarness()
	testutil.AssertStatus(t, h.doRequest(photoUpload(t, h, "user", "equipment_type", photoPNG(t))), http.StatusCreated)
	if p := h.photoRepo.saved; p == nil || p.ReferenceType != "equipment_type" || p.UploadedBy == nil || *p.UploadedBy != h.userID || p.Width != 64 || p.Height != 48 {
		t.Fatalf("stored %+v", h.photoRepo.saved)
	}
	get := func(version, etag string, tenant uuid.UUID) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/photos/"+h.photoRepo.saved.ID.String()+"/"+version, nil)
		req.Header.Set("If-None-Match", etag)
		return h.doRequest(testutil.WithAuth(req, h.userID, tenant, "a@t.de", "viewer"))
	}
	for version, content := range map[string][]byte{"large": h.photoRepo.images.Large, "thumbnail": h.photoRepo.images.Thumbnail} {
		w := get(version, "", h.tenantID)
		testutil.AssertStatus(t, w, http.StatusOK)
		header := w.Header()
		if !bytes.Equal(w.Body.Bytes(), content) || header.Get("Content-Type") != "image/jpeg" || header.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(header.Get("Cache-Control"), "private") || !strings.Contains(header.Get("Cache-Control"), "immutable") || header.Get("Vary") != "Authorization" {
			t.Fatalf("%s: %v", version, header)
		}
		cached := get(version, header.Get("ETag"), h.tenantID)
		if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
			t.Fatalf("%s: no 304 but %d", version, cached.Code)
		}
		// Knowing the address and the ETag does not help another company.
		testutil.AssertStatus(t, get(version, header.Get("ETag"), uuid.New()), http.StatusNotFound)
	}
}

func TestPhotoUploadRejections(t *testing.T) {
	for name, tc := range map[string]struct {
		reference string
		content   []byte
		status    int
	}{
		"svg":             {"equipment", []byte("<svg onload='alert(1)'/>"), http.StatusUnsupportedMediaType},
		"other reference": {"document", photoPNG(t), http.StatusBadRequest},
		"too large":       {"equipment", append(photoPNG(t), make([]byte, domain.MaxPhotoSize)...), http.StatusRequestEntityTooLarge},
	} {
		h := newDocHarness()
		testutil.AssertStatus(t, h.doRequest(photoUpload(t, h, "admin", tc.reference, tc.content)), tc.status)
		if len(h.photoRepo.calls) != 0 {
			t.Errorf("%s: reached the repository", name)
		}
	}
	h := newDocHarness()
	many := strings.TrimSuffix(strings.Repeat(uuid.NewString()+",", 101), ",")
	for _, query := range []string{"equipment=" + many, "types=keine-uuid"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/photos/covers?"+query, nil)
		testutil.AssertStatus(t, h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "admin")), http.StatusBadRequest)
	}
}

func TestEquipmentFilesHaveLabelAndLimitedTypes(t *testing.T) {
	send := func(h *docHarness, name, label string, content []byte) int {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("reference_id", uuid.NewString())
		_ = form.WriteField("reference_type", "equipment")
		_ = form.WriteField("label", label)
		part, _ := form.CreateFormFile("file", name)
		_, _ = part.Write(content)
		_ = form.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/attachments", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		return h.doRequest(testutil.WithAuth(req, h.userID, h.tenantID, "a@t.de", "user")).Code
	}
	h := newDocHarness()
	var label string
	h.attachRepo.createFn = func(_ context.Context, att *domain.Attachment, _ []byte) error { label = att.Label; return nil }
	if code := send(h, "a.pdf", " Prüfprotokoll\u202e 2026\n", pdfBytes); code != http.StatusCreated || label != "Prüfprotokoll 2026" {
		t.Fatalf("%d %q", code, label)
	}
	if code := send(h, "foto.png", strings.Repeat("ü", 120), photoPNG(t)); code != http.StatusCreated {
		t.Fatalf("image: %d", code)
	}
	if code := send(h, "liste.txt", "", []byte("Text")); code != http.StatusUnsupportedMediaType {
		t.Fatalf("text file: %d", code)
	}
	if code := send(h, "a.pdf", strings.Repeat("ü", 121), pdfBytes); code != http.StatusBadRequest {
		t.Fatalf("long label: %d", code)
	}
}
