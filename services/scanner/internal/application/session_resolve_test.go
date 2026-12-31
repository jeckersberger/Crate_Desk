package application

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/rs/zerolog"
)

func TestResolveTypedIdentifierAndTenant(t *testing.T) {
	tenant, item := uuid.New(), uuid.New()
	for _, kind := range []string{"rfid", "barcode", "serial", ""} {
		t.Run(kind, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("kind") != kind || r.URL.EscapedPath() != "/api/v1/scan/resolve/A%2FB%3F%23" || r.Header.Get("Authorization") != "Bearer verified" || r.Header.Get("X-Tenant-ID") != "" {
					t.Error("identifier kind or authentication not preserved")
				}
				json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": item, "tenant_id": tenant, "name": "Item"}})
			}))
			defer upstream.Close()
			svc := NewSessionService(nil, zerolog.Nop(), upstream.URL)
			result, err := svc.Resolve(context.Background(), tenant, "A/B?#", "Bearer verified", kind, nil)
			if err != nil || !result.Found || result.Source != "inventory" {
				t.Fatalf("valid typed lookup: %+v %v", result, err)
			}
		})
	}
}

func TestResolveOnly404MeansUnknown(t *testing.T) {
	for _, status := range []int{404, 400, 401, 403, 409, 429, 500, 503, 302} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "/must-not-follow")
				w.WriteHeader(status)
			}))
			defer upstream.Close()
			svc := NewSessionService(nil, zerolog.Nop(), upstream.URL)
			result, err := svc.Resolve(context.Background(), uuid.New(), "E200ABCD", "Bearer verified", "rfid", nil)
			if status == 404 {
				if err != nil || result == nil || result.Found {
					t.Fatalf("404: %+v %v", result, err)
				}
				return
			}
			app, ok := err.(*apperrors.AppError)
			expected := status
			if status != 400 && status != 401 && status != 403 && status != 409 {
				expected = 503
			}
			if !ok || app.HTTPStatus != expected || result != nil {
				t.Fatalf("status %d acknowledged as unknown: %+v %v", status, result, err)
			}
		})
	}
}

func TestResolveInvalidRepliesNeverEnablePairing(t *testing.T) {
	tenant := uuid.New()
	valid := `{"data":{"id":"` + uuid.NewString() + `","tenant_id":"` + tenant.String() + `"}}`
	for _, body := range []string{"", `{}`, `{"data":null}`, `{"data":[]}`, `{"data":{"id":"bad"}}`, valid + `{}`, strings.Repeat(" ", 1<<20) + valid, `{"data":{"id":"` + uuid.NewString() + `","tenant_id":"` + uuid.NewString() + `"}}`} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		svc := NewSessionService(nil, zerolog.Nop(), upstream.URL)
		result, err := svc.Resolve(context.Background(), tenant, "E200ABCD", "Bearer verified", "rfid", nil)
		upstream.Close()
		app, ok := err.(*apperrors.AppError)
		if !ok || app.HTTPStatus != 502 || result != nil {
			t.Fatalf("invalid reply acknowledged: %+v %v", result, err)
		}
	}
}

func TestResolveTransportAndInvalidKindNeverEnablePairing(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	upstream.Close()
	svc := NewSessionService(nil, zerolog.Nop(), upstream.URL)
	for _, kind := range []string{"rfid", "invalid"} {
		result, err := svc.Resolve(context.Background(), uuid.New(), "E200ABCD", "Bearer verified", kind, nil)
		app, ok := err.(*apperrors.AppError)
		expected := 503
		if kind == "invalid" {
			expected = 400
		}
		if !ok || app.HTTPStatus != expected || result != nil {
			t.Fatalf("failed lookup acknowledged: %+v %v", result, err)
		}
	}
}
