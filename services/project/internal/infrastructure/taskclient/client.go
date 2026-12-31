// Package taskclient resolves the people, customers and devices of tasks and
// hands task messages to the notification service.
package taskclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

const maxAnswer = 4 << 20

// Config holds the base URLs of the services.
type Config struct {
	AuthURL         string
	CustomerURL     string
	InventoryURL    string
	NotificationURL string
	// NotificationCredential identifies this service: reminders are sent without
	// a signed-in user.
	NotificationCredential string
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// UserNames implements domain.TaskDirectory: active people of the caller's tenant.
func (c *Client) UserNames(ctx context.Context, authorization string) (map[uuid.UUID]string, error) {
	var people []struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}
	if err := c.lookup(ctx, authorization, c.cfg.AuthURL, "/api/v1/users/names", &people, domain.ErrTaskReference); err != nil {
		return nil, err
	}
	names := make(map[uuid.UUID]string, len(people))
	for _, person := range people {
		names[person.ID] = person.Name
	}
	return names, nil
}

// CustomerName implements domain.TaskDirectory.
func (c *Client) CustomerName(ctx context.Context, authorization string, tenant, id uuid.UUID) (string, error) {
	var customer struct {
		record
		Name string `json:"company_name"`
	}
	if err := c.lookup(ctx, authorization, c.cfg.CustomerURL, "/api/v1/customers/"+id.String(), &customer, domain.ErrTaskCustomer); err != nil {
		return "", err
	}
	if !customer.is(tenant, id) {
		return "", domain.ErrTaskCustomer
	}
	return customer.Name, nil
}

// EquipmentName implements domain.TaskDirectory.
func (c *Client) EquipmentName(ctx context.Context, authorization string, tenant, id uuid.UUID) (string, error) {
	var device struct {
		record
		Name string `json:"name"`
	}
	if err := c.lookup(ctx, authorization, c.cfg.InventoryURL, "/api/v1/equipment/"+id.String(), &device, domain.ErrTaskEquipment); err != nil {
		return "", err
	}
	if !device.is(tenant, id) {
		return "", domain.ErrTaskEquipment
	}
	return device.Name, nil
}

type record struct {
	ID       uuid.UUID `json:"id"`
	TenantID uuid.UUID `json:"tenant_id"`
}

func (r record) is(tenant, id uuid.UUID) bool { return r.ID == id && r.TenantID == tenant }

// lookup forwards the caller's token, so every service applies its own rules.
func (c *Client) lookup(ctx context.Context, authorization, base, path string, target any, notFound error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path, nil)
	if err != nil {
		return domain.ErrTaskReference
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return domain.ErrTaskReference
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return notFound
	default:
		return domain.ErrTaskReference
	}
	envelope := struct {
		Data any `json:"data"`
	}{Data: target}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&envelope); err != nil {
		return domain.ErrTaskReference
	}
	return nil
}

// Send implements application.TaskSender. The id makes a repetition harmless.
func (c *Client) Send(ctx context.Context, n domain.TaskNotification, title, message string) error {
	body, err := json.Marshal(map[string]any{
		"id": n.ID, "tenant_id": n.Task.TenantID, "user_id": n.UserID, "type": "task_" + n.Kind,
		"title": title, "message": message, "reference_id": n.Task.ID, "reference_type": "project_task",
	})
	if err != nil {
		return fmt.Errorf("encode notification: %w", err)
	}
	url := strings.TrimRight(c.cfg.NotificationURL, "/") + "/internal/v1/notifications"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create notification request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Service-Credential", c.cfg.NotificationCredential)
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated && res.StatusCode != http.StatusOK {
		return fmt.Errorf("notification service answered with status %d", res.StatusCode)
	}
	return nil
}

var _ domain.TaskDirectory = (*Client)(nil)
