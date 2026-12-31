// Package references checks devices and projects at the services that own them.
package references

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

type Client struct {
	inventoryURL string
	projectURL   string
	http         *http.Client
}

func NewClient(inventoryURL, projectURL string) *Client {
	return &Client{
		inventoryURL: strings.TrimRight(inventoryURL, "/"),
		projectURL:   strings.TrimRight(projectURL, "/"),
		http: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *Client) Equipment(ctx context.Context, authorization string, tenantID, id uuid.UUID) (string, error) {
	return c.lookup(ctx, c.inventoryURL+"/api/v1/equipment/", authorization, tenantID, id, domain.ErrEquipmentNotFound)
}

func (c *Client) Project(ctx context.Context, authorization string, tenantID, id uuid.UUID) (string, error) {
	return c.lookup(ctx, c.projectURL+"/api/v1/projects/", authorization, tenantID, id, domain.ErrProjectNotFound)
}

func (c *Client) lookup(ctx context.Context, endpoint, authorization string, tenantID, id uuid.UUID, notFound error) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+id.String(), nil)
	if err != nil {
		return "", domain.ErrReferenceUnchecked
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return "", domain.ErrReferenceUnchecked
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return "", notFound
	case http.StatusUnauthorized:
		return "", apperrors.ErrUnauthorized
	case http.StatusForbidden:
		return "", apperrors.ErrForbidden
	default:
		return "", domain.ErrReferenceUnchecked
	}

	var body struct {
		Data struct {
			ID       uuid.UUID `json:"id"`
			TenantID uuid.UUID `json:"tenant_id"`
			Name     string    `json:"name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return "", domain.ErrReferenceUnchecked
	}
	if body.Data.ID != id || body.Data.TenantID != tenantID {
		return "", notFound
	}
	name := []rune(strings.TrimSpace(body.Data.Name))
	if len(name) > 255 {
		name = name[:255]
	}
	return string(name), nil
}
