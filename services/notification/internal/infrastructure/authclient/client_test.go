package authclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestClientAsksWithCredential(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Service-Credential") != "geheim" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(status)
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /internal/v1/automation/tenants/" + tenant.String() + "/recipients?roles=admin%2Cmanager":
			_, _ = w.Write([]byte(`{"data":["` + user.String() + `"]}`))
		case "POST /internal/v1/automation/read-tokens":
			_, _ = w.Write([]byte(`{"data":[{"tenant_id":"` + tenant.String() + `","access_token":"t"}]}`))
		default:
			t.Errorf("%s %s", r.Method, r.URL)
		}
	}))
	defer server.Close()
	ctx, client := context.Background(), New(server.URL+"/", "geheim")
	if users, err := client.Recipients(ctx, tenant, []string{"admin", "manager"}); err != nil || len(users) != 1 || users[0] != user {
		t.Fatalf("%v %v", users, err)
	}
	if tokens, err := client.ReadTokens(ctx); err != nil || tokens[tenant] != "t" {
		t.Fatalf("%v %v", tokens, err)
	}
	if _, err := New(server.URL, "falsch").Recipients(ctx, tenant, []string{"admin"}); err == nil {
		t.Fatal("falscher Schlüssel muss ein Fehler sein")
	}
	status = http.StatusServiceUnavailable
	if _, err := client.ReadTokens(ctx); err == nil {
		t.Fatal("eine Störung muss ein Fehler sein")
	}
}
