package taskclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func TestLookupsForwardTheTokenAndCheckTheTenant(t *testing.T) {
	tenant, id := uuid.New(), uuid.New()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Error("token not forwarded")
		}
		w.WriteHeader(status)
		if r.URL.Path == "/api/v1/users/names" {
			json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": id, "name": "Willi Werk"}}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id, "tenant_id": tenant, "company_name": "Stadt Musterau", "name": "Mischpult"}})
	}))
	defer server.Close()
	c, ctx := New(Config{AuthURL: server.URL, CustomerURL: server.URL + "/", InventoryURL: server.URL}), context.Background()
	if names, err := c.UserNames(ctx, "Bearer token"); err != nil || names[id] != "Willi Werk" {
		t.Fatalf("names: %v %v", names, err)
	}
	if name, err := c.CustomerName(ctx, "Bearer token", tenant, id); err != nil || name != "Stadt Musterau" {
		t.Fatalf("customer: %q %v", name, err)
	}
	if name, err := c.EquipmentName(ctx, "Bearer token", tenant, id); err != nil || name != "Mischpult" {
		t.Fatalf("device: %q %v", name, err)
	}
	if _, err := c.EquipmentName(ctx, "Bearer token", uuid.New(), id); !errors.Is(err, domain.ErrTaskEquipment) {
		t.Fatalf("foreign device: %v", err)
	}
	status = http.StatusNotFound
	if _, err := c.CustomerName(ctx, "Bearer token", tenant, id); !errors.Is(err, domain.ErrTaskCustomer) {
		t.Fatalf("missing customer: %v", err)
	}
	status = http.StatusInternalServerError
	if _, err := c.UserNames(ctx, "Bearer token"); !errors.Is(err, domain.ErrTaskReference) {
		t.Fatalf("broken service: %v", err)
	}
}

func TestSendUsesTheServiceCredentialAndStableID(t *testing.T) {
	message := domain.TaskNotification{ID: uuid.New(), UserID: uuid.New(), Kind: domain.TaskDue, Task: domain.Task{ID: uuid.New(), TenantID: uuid.New()}}
	status := http.StatusCreated
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path != "/internal/v1/notifications" || r.Header.Get("X-Service-Credential") != "secret" ||
			body["id"] != message.ID.String() || body["tenant_id"] != message.Task.TenantID.String() || body["type"] != "task_due" || body["reference_type"] != "project_task" {
			t.Errorf("request: %s %v", r.URL.Path, body)
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	c := New(Config{NotificationURL: server.URL, NotificationCredential: "secret"})
	for _, test := range []struct {
		status int
		ok     bool
	}{{http.StatusCreated, true}, {http.StatusOK, true}, {http.StatusUnauthorized, false}, {http.StatusBadGateway, false}} {
		status = test.status
		if err := c.Send(context.Background(), message, "Aufgabe fällig", ""); (err == nil) != test.ok {
			t.Errorf("%d: %v", test.status, err)
		}
	}
}
