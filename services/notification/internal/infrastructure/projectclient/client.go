// Package projectclient asks the project service about projects on behalf of
// the signed-in user.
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
)

var errUnavailable = apperrors.New("PROJECT_SERVICE_UNAVAILABLE", "Das Projekt konnte gerade nicht geprüft werden. Bitte erneut versuchen.", http.StatusServiceUnavailable)

type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 5 * time.Second}}
}

// Name returns the project name if the caller may see the project.
func (c *Client) Name(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/projects/"+projectID.String(), nil)
	if err != nil {
		return "", errUnavailable
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return "", errUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusForbidden:
		return "", apperrors.Wrap(apperrors.ErrNotFound, "Das Projekt wurde nicht gefunden.")
	default:
		return "", errUnavailable
	}
	var envelope struct {
		Data struct {
			ID       uuid.UUID `json:"id"`
			TenantID uuid.UUID `json:"tenant_id"`
			Name     string    `json:"name"`
		} `json:"data"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&envelope); err != nil {
		return "", errUnavailable
	}
	if envelope.Data.ID != projectID || envelope.Data.TenantID != tenantID {
		return "", apperrors.Wrap(apperrors.ErrNotFound, "Das Projekt wurde nicht gefunden.")
	}
	return envelope.Data.Name, nil
}
