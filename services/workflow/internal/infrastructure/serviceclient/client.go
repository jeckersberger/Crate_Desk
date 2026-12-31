// Package serviceclient talks to the project, auth and notification services.
package serviceclient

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

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"
)

// Config holds the base URLs of the services.
type Config struct {
	ProjectURL      string
	AuthURL         string
	NotificationURL string
	// NotificationCredential identifies this service: the next person is also
	// notified when someone without management rights completes a step.
	NotificationCredential string
}

// Client forwards the caller's token, so every service applies its own
// authentication and tenant isolation.
type Client struct {
	cfg  Config
	http *http.Client
}

// New creates a client for the given services.
func New(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// ProjectName implements domain.Directory.
func (c *Client) ProjectName(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error) {
	var project struct {
		ID       uuid.UUID `json:"id"`
		TenantID uuid.UUID `json:"tenant_id"`
		Name     string    `json:"name"`
	}
	url := strings.TrimRight(c.cfg.ProjectURL, "/") + "/api/v1/projects/" + projectID.String()
	if err := c.lookup(ctx, authorization, url, &project, domain.ErrProjectNotFound); err != nil {
		return "", err
	}
	if project.ID != projectID || project.TenantID != tenantID {
		return "", domain.ErrProjectNotFound
	}
	return project.Name, nil
}

// UserName implements domain.Directory.
func (c *Client) UserName(ctx context.Context, authorization string, tenantID, userID uuid.UUID) (string, error) {
	var user struct {
		ID        uuid.UUID `json:"id"`
		TenantID  uuid.UUID `json:"tenant_id"`
		Email     string    `json:"email"`
		FirstName string    `json:"first_name"`
		LastName  string    `json:"last_name"`
		IsActive  bool      `json:"is_active"`
	}
	url := strings.TrimRight(c.cfg.AuthURL, "/") + "/api/v1/users/" + userID.String()
	if err := c.lookup(ctx, authorization, url, &user, domain.ErrRecipientNotFound); err != nil {
		return "", err
	}
	if user.ID != userID || user.TenantID != tenantID || !user.IsActive {
		return "", domain.ErrRecipientNotFound
	}
	if name := strings.TrimSpace(user.FirstName + " " + user.LastName); name != "" {
		return name, nil
	}
	return user.Email, nil
}

// lookup reads one record from the {data, error} envelope.
func (c *Client) lookup(ctx context.Context, authorization, url string, target any, notFound error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return domain.ErrReferenceUnavailable
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return domain.ErrReferenceUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return notFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return apperrors.ErrForbidden
	default:
		return domain.ErrReferenceUnavailable
	}
	envelope := struct {
		Data any `json:"data"`
	}{Data: target}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope); err != nil {
		return domain.ErrReferenceUnavailable
	}
	return nil
}

// Notify implements domain.Notifier. Only 201 Created counts as delivered.
func (c *Client) Notify(ctx context.Context, authorization string, n domain.Notification) error {
	body, err := json.Marshal(map[string]any{
		"user_id": n.UserID, "type": "workflow_step", "title": n.Title, "message": n.Message,
		"reference_id": n.InstanceID, "reference_type": "workflow_instance",
	})
	if err != nil {
		return fmt.Errorf("encode notification: %w", err)
	}
	url := strings.TrimRight(c.cfg.NotificationURL, "/") + "/api/v1/notifications"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create notification request: %w", err)
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.NotificationCredential != "" {
		req.Header.Set("X-Service-Credential", c.cfg.NotificationCredential)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		return fmt.Errorf("notification service answered with status %d", res.StatusCode)
	}
	return nil
}

var (
	_ domain.Directory = (*Client)(nil)
	_ domain.Notifier  = (*Client)(nil)
)
