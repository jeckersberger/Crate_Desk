package peer

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func TestClient(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   int // HTTP-Status des Fehlers, 0 = kein Fehler
	}{
		"list":              {200, `{"data":["a"],"meta":{"total":7}}`, 0},
		"message passed on": {409, `{"data":null,"error":{"code":"X","message":"Geht nicht."}}`, 409},
		"foreign page":      {200, `<html>`, 503},
		"wrong shape":       {200, `{"data":{}}`, 503},
		"no data":           {200, `{}`, 503},
		"server error":      {500, `{"error":{"code":"X","message":"intern"}}`, 503},
		"redirect":          {302, `{"data":["a"]}`, 503},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer x" || r.URL.Path != "/list" {
					t.Errorf("unexpected request %s", r.URL)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			var items []string
			total, err := New(server.URL+"/", "Der Dienst").Get(context.Background(), "/list", "Bearer x", &items)
			if tc.want == 0 {
				if err != nil || total != 7 || len(items) != 1 {
					t.Fatal(total, items, err)
				}
				return
			}
			var app *apperrors.AppError
			if !stderrors.As(err, &app) || app.HTTPStatus != tc.want {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
	if _, err := New("http://127.0.0.1:1", "Der Dienst").Get(context.Background(), "/", "Bearer x", nil); err == nil {
		t.Fatal("an unreachable service must be reported")
	}
	if err := New("http://127.0.0.1:1", "Der Dienst").Post(context.Background(), "/", "", nil, nil); !stderrors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatal(err)
	}
}

func TestClientWithCredentialAndPatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.Header.Get("X-Service-Credential") != "geheim" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s %v", r.Method, r.Header)
		}
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write([]byte(`{"data":"ok"}`))
	}))
	defer server.Close()
	client, answer := New(server.URL, "Der Dienst").WithCredential("geheim"), ""
	if err := client.Patch(context.Background(), "/", "", map[string]string{"a": "b"}, &answer); err != nil || answer != "ok" {
		t.Fatal(answer, err)
	}
	if err := client.WithTimeout(time.Millisecond).Patch(context.Background(), "/", "", nil, nil); err == nil {
		t.Fatal("the shorter timeout must count")
	}
}
