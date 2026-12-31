package httphandler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type photoStoreStub struct {
	calls         int
	tenant, actor uuid.UUID
	raw           []byte
}

func (s *photoStoreStub) Put(_ context.Context, tenant, actor, event, id uuid.UUID, picture domain.PhotoImage) (*domain.Photo, bool, error) {
	s.calls++
	s.tenant = tenant
	s.actor = actor
	return &domain.Photo{ID: id, EventID: event, TenantID: tenant, UploadedBy: actor}, true, nil
}
func (s *photoStoreStub) ListEvent(_ context.Context, tenant, event uuid.UUID) ([]domain.Photo, error) {
	s.calls++
	s.tenant = tenant
	return []domain.Photo{}, nil
}
func (s *photoStoreStub) List(_ context.Context, tenant uuid.UUID, f domain.PhotoFilter) ([]domain.Photo, int64, error) {
	s.calls++
	s.tenant = tenant
	return []domain.Photo{}, 0, nil
}
func (s *photoStoreStub) Content(_ context.Context, tenant, event, id uuid.UUID) (*domain.Photo, []byte, error) {
	s.calls++
	s.tenant = tenant
	sum := sha256.Sum256(s.raw)
	return &domain.Photo{ID: id, ContentType: "image/png", SHA256: hex.EncodeToString(sum[:])}, s.raw, nil
}
func photoHTTPRouter(s domain.PhotoRepository) *chi.Mux {
	h := NewPhotoHandler(application.NewPhotoService(s))
	r := chi.NewRouter()
	r.Use(scannerBodyLimit)
	r.Use(testutil.TestJWTMiddleware())
	r.Put("/api/v1/scanner/events/{eventID}/photos/{photoID}", h.Put)
	r.Get("/api/v1/scanner/events/{eventID}/photos", h.ListEvent)
	r.Get("/api/v1/scanner/events/{eventID}/photos/{photoID}/content", h.Content)
	r.Get("/api/v1/scanner/photos", h.List)
	return r
}
func photoPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
func TestPhotoHTTPRolesDecodeAndByteLimit(t *testing.T) {
	tenant, actor, event, id := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	path := "/api/v1/scanner/events/" + event.String() + "/photos/" + id.String()
	valid := photoPNG(t)
	for _, tc := range []struct {
		name, role, mime string
		raw              []byte
		status           int
	}{{"noauth", "", "image/png", valid, 401}, {"viewer", "viewer", "image/png", valid, 403}, {"user", "user", "image/png", valid, 201}, {"manager", "manager", "image/png", valid, 201}, {"admin", "admin", "image/png", valid, 201}, {"wrongmime", "user", "image/jpeg", valid, 400}, {"invalid", "user", "image/png", []byte("bad"), 400}, {"large", "user", "image/png", make([]byte, domain.PhotoMaxBytes+1), 413}} {
		t.Run(tc.name, func(t *testing.T) {
			store := &photoStoreStub{}
			req := httptest.NewRequest("PUT", path, bytes.NewReader(tc.raw))
			req.Header.Set("Content-Type", tc.mime)
			if tc.role != "" {
				req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "photo@test.invalid", tc.role))
			}
			req.Header.Set("X-Tenant-ID", uuid.NewString())
			w := httptest.NewRecorder()
			photoHTTPRouter(store).ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("%d != %d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.status == 201 && (store.calls != 1 || store.tenant != tenant || store.actor != actor) {
				t.Fatal("wrong trusted identity")
			}
			if tc.status >= 400 && store.calls != 0 {
				t.Fatal("invalid upload reached persistence")
			}
		})
	}
	// Unknown length streams receive the same hard limit.
	req := httptest.NewRequest("PUT", path, bytes.NewReader(make([]byte, domain.PhotoMaxBytes+1)))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(actor, tenant, "photo@test.invalid", "user"))
	w := httptest.NewRecorder()
	photoHTTPRouter(&photoStoreStub{}).ServeHTTP(w, req)
	if w.Code != 413 {
		t.Fatal("chunked upload escaped byte limit")
	}
}
func TestPhotoHTTPFiltersProtectedContentAndNarrowBodyExemption(t *testing.T) {
	tenant, actor, event, id := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	token := "Bearer " + testutil.MakeTestToken(actor, tenant, "photo@test.invalid", "viewer")
	store := &photoStoreStub{raw: photoPNG(t)}
	router := photoHTTPRouter(store)
	for _, query := range []string{"", "?equipment_id=bad", "?project_id=" + uuid.Nil.String(), "?equipment_id=" + id.String() + "&page=0", "?equipment_id=" + id.String() + "&per_page=101", "?project_id=" + id.String() + "&unknown=1", "?project_id=" + id.String() + "&page=1&page=2"} {
		req := httptest.NewRequest("GET", "/api/v1/scanner/photos"+query, nil)
		req.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 400 {
			t.Fatal("bad filter accepted", query, w.Code)
		}
	}
	req := httptest.NewRequest("GET", "/api/v1/scanner/photos?project_id="+id.String(), nil)
	req.Header.Set("Authorization", token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"total":0`) {
		t.Fatal("project filter missing metadata")
	}
	path := "/api/v1/scanner/events/" + event.String() + "/photos/" + id.String() + "/content"
	req = httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", token)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), store.raw) || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Digest") == "" {
		t.Fatal("binary safety/digest/original changed")
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatal("public evidence read")
	}
	read := scannerBodyLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(413)
			return
		}
		w.WriteHeader(200)
	}))
	photoPath := strings.TrimSuffix(path, "/content")
	for _, tc := range []struct {
		method, path string
		status       int
	}{{"PUT", photoPath, 200}, {"POST", photoPath, 413}, {"PUT", photoPath + "/other", 413}, {"POST", "/api/v1/scanner/bulk", 413}, {"PUT", "/api/v1/scanner/events/bad/photos/" + id.String(), 413}} {
		w := httptest.NewRecorder()
		read.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, bytes.NewReader(make([]byte, 1100000))))
		if w.Code != tc.status {
			t.Fatal("body exemption too broad or absent", tc.path, w.Code)
		}
	}
}
