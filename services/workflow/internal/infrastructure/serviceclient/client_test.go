package serviceclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

func serve(t *testing.T, path string, status int, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || r.Header.Get("Authorization") != "Bearer x" {
			t.Errorf("unexpected request %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return New(Config{ProjectURL: server.URL, AuthURL: server.URL + "/", NotificationURL: server.URL})
}

func TestProjectName(t *testing.T) {
	tenant, project := uuid.New(), uuid.New()
	body := func(tenantID uuid.UUID) string {
		return fmt.Sprintf(`{"data":{"id":%q,"tenant_id":%q,"name":"Stadtfest"},"error":null}`, project, tenantID)
	}
	for name, tt := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"found":          {http.StatusOK, body(tenant), nil},
		"foreign tenant": {http.StatusOK, body(uuid.New()), domain.ErrProjectNotFound},
		"unknown":        {http.StatusNotFound, `{}`, domain.ErrProjectNotFound},
		"broken":         {http.StatusOK, `<html>`, domain.ErrReferenceUnavailable},
		"down":           {http.StatusBadGateway, ``, domain.ErrReferenceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			client := serve(t, "/api/v1/projects/"+project.String(), tt.status, tt.body)
			got, err := client.ProjectName(context.Background(), "Bearer x", tenant, project)
			if !errors.Is(err, tt.want) || (tt.want == nil && got != "Stadtfest") {
				t.Fatalf("ProjectName() = %q, %v; want error %v", got, err, tt.want)
			}
		})
	}
}

func TestUserName(t *testing.T) {
	tenant, user := uuid.New(), uuid.New()
	body := func(tenantID uuid.UUID, first string, active bool) string {
		return fmt.Sprintf(`{"data":{"id":%q,"tenant_id":%q,"email":"a@example.invalid","first_name":%q,"last_name":"","is_active":%t}}`, user, tenantID, first, active)
	}
	for name, tt := range map[string]struct {
		body string
		want string
		err  error
	}{
		"named":          {body(tenant, "Alex", true), "Alex", nil},
		"without name":   {body(tenant, "", true), "a@example.invalid", nil},
		"inactive":       {body(tenant, "Alex", false), "", domain.ErrRecipientNotFound},
		"foreign tenant": {body(uuid.New(), "Alex", true), "", domain.ErrRecipientNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			client := serve(t, "/api/v1/users/"+user.String(), http.StatusOK, tt.body)
			got, err := client.UserName(context.Background(), "Bearer x", tenant, user)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Fatalf("UserName() = %q, %v; want %q, %v", got, err, tt.want, tt.err)
			}
		})
	}
}

func TestNotifySendsTheFormatOfTheNotificationService(t *testing.T) {
	notification := domain.Notification{UserID: uuid.New(), Title: "Rücknahme", Message: "Schritt 2 von 3: Zählen", InstanceID: uuid.New()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got map[string]string
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/notifications" || r.Header.Get("Authorization") != "Bearer x" ||
			r.Header.Get("X-Service-Credential") != "dienst" || got["user_id"] != notification.UserID.String() || got["type"] == "" || got["title"] != notification.Title ||
			got["message"] != notification.Message || got["reference_id"] != notification.InstanceID.String() || got["reference_type"] != "workflow_instance" {
			t.Errorf("unexpected notification %s %s %v", r.Method, r.URL.Path, got)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	if err := New(Config{NotificationURL: server.URL, NotificationCredential: "dienst"}).Notify(context.Background(), "Bearer x", notification); err != nil {
		t.Fatal(err)
	}
	if err := serve(t, "/api/v1/notifications", http.StatusInternalServerError, "").Notify(context.Background(), "Bearer x", notification); err == nil {
		t.Fatal("a failed delivery was reported as success")
	}
}
