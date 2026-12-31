// Package authclient prüft Benutzerkonten beim Auth-Dienst.
package authclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// Client reicht den Anmeldenachweis des Aufrufers weiter, damit der Auth-Dienst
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

// RequireActive implements domain.AccountDirectory.
func (c *Client) RequireActive(ctx context.Context, authorization string, tenantID, userID uuid.UUID) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/users/"+userID.String(), nil)
	if err != nil {
		return domain.ErrAccountsUnavailable
	}
	req.Header.Set("Authorization", authorization)
	res, err := c.http.Do(req)
	if err != nil {
		return domain.ErrAccountsUnavailable
	}
	defer res.Body.Close()
	var envelope struct {
		Data struct {
			ID       uuid.UUID `json:"id"`
			TenantID uuid.UUID `json:"tenant_id"`
			IsActive bool      `json:"is_active"`
		} `json:"data"`
		Error *struct{} `json:"error"`
	}
	// Antworten ohne Umschlag stammen nicht vom Dienst selbst, etwa bei falscher Adresse.
	valid := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope) == nil
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return apperrors.ErrUnauthorized
	case res.StatusCode == http.StatusForbidden:
		return apperrors.ErrForbidden
	case valid && res.StatusCode == http.StatusNotFound && envelope.Error != nil:
		return domain.ErrAccountNotFound
	case !valid || res.StatusCode != http.StatusOK:
		return domain.ErrAccountsUnavailable
	case envelope.Data.ID != userID || envelope.Data.TenantID != tenantID:
		return domain.ErrAccountNotFound
	case !envelope.Data.IsActive:
		return domain.ErrAccountInactive
	}
	return nil
}

var _ domain.AccountDirectory = (*Client)(nil)
