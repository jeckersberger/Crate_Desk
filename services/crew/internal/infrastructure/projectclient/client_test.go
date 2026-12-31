package projectclient_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/infrastructure/projectclient"
)

func TestName(t *testing.T) {
	tenant, project := uuid.New(), uuid.New()
	ok := fmt.Sprintf(`{"data":{"id":%q,"tenant_id":%q,"name":"Messe"},"error":null}`, project, tenant)
	missing := `{"data":null,"error":{"message":"not found"}}`
	for name, test := range map[string]struct {
		code int
		body string
		want error
	}{
		"gefunden": {200, ok, nil}, "fehlt": {404, missing, domain.ErrTimeProjectNotFound}, "verboten": {403, missing, domain.ErrTimeProjectNotFound},
		"falsche adresse": {404, "404 page not found", domain.ErrProjectsUnavailable}, "störung": {500, missing, domain.ErrProjectsUnavailable},
		"umleitung": {302, ok, domain.ErrProjectsUnavailable}, "fremder mandant": {200, fmt.Sprintf(`{"data":{"id":%q,"tenant_id":%q}}`, project, uuid.New()), domain.ErrTimeProjectNotFound},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/projects/"+project.String() || r.Header.Get("Authorization") != "Bearer x" {
				t.Errorf("request %s %q", r.URL.Path, r.Header.Get("Authorization"))
			}
			w.WriteHeader(test.code)
			_, _ = w.Write([]byte(test.body))
		}))
		got, err := projectclient.New(server.URL+"/").Name(context.Background(), "Bearer x", tenant, project)
		server.Close()
		if !errors.Is(err, test.want) || err == nil && got != "Messe" {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
