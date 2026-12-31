// Package crewclient resolves drivers at the crew service.
package crewclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// Client forwards the caller's token, so the crew service applies its own
// authentication and tenant isolation.
type Client struct {
	baseURL string
	http    *http.Client
}

// New creates a client for the crew service.
func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Account implements domain.DriverDirectory. Inactive crew members have no
// account on a tour, even if the link still exists.
func (c *Client) Account(ctx context.Context, authorization string, tenantID, crewMemberID uuid.UUID) (*uuid.UUID, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/crew/"+crewMemberID.String(), nil)
	if err != nil {
		return nil, domain.ErrCrewUnavailable
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, domain.ErrCrewUnavailable
	}
	defer res.Body.Close()
	var envelope struct {
		Data struct {
			ID       uuid.UUID  `json:"id"`
			TenantID uuid.UUID  `json:"tenant_id"`
			UserID   *uuid.UUID `json:"user_id"`
			IsActive bool       `json:"is_active"`
		} `json:"data"`
		Error *struct{} `json:"error"`
	}
	// An answer without envelope does not come from the service itself.
	valid := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope) == nil
	member := envelope.Data
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, apperrors.ErrUnauthorized
	case res.StatusCode == http.StatusForbidden:
		return nil, apperrors.ErrForbidden
	case valid && res.StatusCode == http.StatusNotFound && envelope.Error != nil:
		return nil, domain.ErrDriverNotFound
	case !valid || res.StatusCode != http.StatusOK:
		return nil, domain.ErrCrewUnavailable
	case member.ID != crewMemberID || member.TenantID != tenantID:
		return nil, domain.ErrDriverNotFound
	case !member.IsActive:
		return nil, nil
	}
	return member.UserID, nil
}

var _ domain.DriverDirectory = (*Client)(nil)
