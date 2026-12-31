// Package projectclient resolves projects through the project service.
package projectclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

// Client forwards the caller's token, so the project service applies its own
// authentication and tenant isolation.
type Client struct {
	baseURL string
	http    *http.Client
}

// New creates a client for the given project service base URL.
func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// ProjectName implements domain.ProjectDirectory.
func (c *Client) ProjectName(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/projects/"+projectID.String(), nil)
	if err != nil {
		return "", domain.ErrProjectUnavailable
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return "", domain.ErrProjectUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return "", domain.ErrProjectNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", apperrors.ErrForbidden
	default:
		return "", domain.ErrProjectUnavailable
	}
	var envelope struct {
		Data struct {
			ID       uuid.UUID `json:"id"`
			TenantID uuid.UUID `json:"tenant_id"`
			Name     string    `json:"name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope); err != nil {
		return "", domain.ErrProjectUnavailable
	}
	if envelope.Data.ID != projectID || envelope.Data.TenantID != tenantID {
		return "", domain.ErrProjectNotFound
	}
	return envelope.Data.Name, nil
}

var _ domain.ProjectDirectory = (*Client)(nil)
