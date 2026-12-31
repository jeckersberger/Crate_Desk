// Package projectclient fragt den Projekt-Dienst nach Projekten des Aufrufers.
package projectclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// Client reicht den Anmeldenachweis des Aufrufers weiter, damit der Projekt-Dienst
// Rechte und Mandant selbst prüft.
type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Name implements domain.ProjectDirectory.
func (c *Client) Name(ctx context.Context, authorization string, tenantID, projectID uuid.UUID) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/projects/"+projectID.String(), nil)
	if err != nil {
		return "", domain.ErrProjectsUnavailable
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return "", domain.ErrProjectsUnavailable
	}
	defer res.Body.Close()
	var envelope struct {
		Data struct {
			ID       uuid.UUID `json:"id"`
			TenantID uuid.UUID `json:"tenant_id"`
			Name     string    `json:"name"`
		} `json:"data"`
		Error *struct{} `json:"error"`
	}
	// Antworten ohne Umschlag stammen nicht vom Dienst selbst, etwa bei falscher Adresse.
	valid := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&envelope) == nil
	switch {
	case valid && envelope.Error != nil && (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusForbidden):
		return "", domain.ErrTimeProjectNotFound
	case !valid || res.StatusCode != http.StatusOK:
		return "", domain.ErrProjectsUnavailable
	case envelope.Data.ID != projectID || envelope.Data.TenantID != tenantID:
		return "", domain.ErrTimeProjectNotFound
	}
	return envelope.Data.Name, nil
}

var _ domain.ProjectDirectory = (*Client)(nil)
