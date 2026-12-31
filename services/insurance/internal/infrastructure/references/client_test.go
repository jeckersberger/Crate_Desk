package references

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

func TestClientChecksOwnerAndStatus(t *testing.T) {
	tenant, own, foreign, broken := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/equipment/" + own.String(), "/api/v1/projects/" + own.String():
			fmt.Fprintf(w, `{"data":{"id":%q,"tenant_id":%q,"name":" Mischpult "}}`, own, tenant)
		case "/api/v1/equipment/" + foreign.String():
			fmt.Fprintf(w, `{"data":{"id":%q,"tenant_id":%q,"name":"Fremd"}}`, foreign, uuid.New())
		case "/api/v1/equipment/" + broken.String():
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, ctx := NewClient(server.URL+"/", server.URL), context.Background()

	if name, err := client.Equipment(ctx, "Bearer token", tenant, own); err != nil || name != "Mischpult" {
		t.Fatalf("own device: %q %v", name, err)
	}
	if name, err := client.Project(ctx, "Bearer token", tenant, own); err != nil || name != "Mischpult" {
		t.Fatalf("own project: %q %v", name, err)
	}
	if _, err := client.Equipment(ctx, "Bearer token", tenant, foreign); !errors.Is(err, domain.ErrEquipmentNotFound) {
		t.Fatalf("foreign device: %v", err)
	}
	if _, err := client.Project(ctx, "Bearer token", tenant, uuid.New()); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("unknown project: %v", err)
	}
	if _, err := client.Equipment(ctx, "Bearer token", tenant, broken); !errors.Is(err, domain.ErrReferenceUnchecked) {
		t.Fatalf("failing service: %v", err)
	}
	server.Close()
	if _, err := client.Equipment(ctx, "Bearer token", tenant, own); !errors.Is(err, domain.ErrReferenceUnchecked) {
		t.Fatalf("unreachable service: %v", err)
	}
}
