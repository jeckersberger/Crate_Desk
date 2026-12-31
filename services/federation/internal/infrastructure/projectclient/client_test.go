package projectclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

func TestProjectName(t *testing.T) {
	tenant, project := uuid.New(), uuid.New()
	body := func(tenantID uuid.UUID) string {
		return fmt.Sprintf(`{"data":{"id":%q,"tenant_id":%q,"name":"Stadtfest"},"error":null}`, project, tenantID)
	}
	tests := map[string]struct {
		status int
		body   string
		want   error
	}{
		"found":          {http.StatusOK, body(tenant), nil},
		"foreign tenant": {http.StatusOK, body(uuid.New()), domain.ErrProjectNotFound},
		"unknown":        {http.StatusNotFound, `{}`, domain.ErrProjectNotFound},
		"broken":         {http.StatusOK, `<html>`, domain.ErrProjectUnavailable},
		"down":           {http.StatusBadGateway, ``, domain.ErrProjectUnavailable},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/projects/"+project.String() || r.Header.Get("Authorization") != "Bearer x" {
					t.Errorf("unexpected request %s %q", r.URL.Path, r.Header.Get("Authorization"))
				}
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			name, err := New(server.URL).ProjectName(context.Background(), "Bearer x", tenant, project)
			if !errors.Is(err, tt.want) || (tt.want == nil && name != "Stadtfest") {
				t.Fatalf("ProjectName() = %q, %v; want error %v", name, err, tt.want)
			}
		})
	}
}
