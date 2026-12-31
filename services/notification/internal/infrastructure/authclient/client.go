// Package authclient fragt den Auth-Dienst nach Empfängern und Lesezugängen für
// Hinweise, die kein angemeldeter Benutzer auslöst.
package authclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type Client struct {
	base, credential string
	http             *http.Client
}

func New(baseURL, credential string) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/") + "/internal/v1/automation", credential: credential, http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Recipients implements domain.RecipientDirectory.
func (c *Client) Recipients(ctx context.Context, tenantID uuid.UUID, roles []string) ([]uuid.UUID, error) {
	var users []uuid.UUID
	err := c.call(ctx, http.MethodGet, "/tenants/"+tenantID.String()+"/recipients?roles="+url.QueryEscape(strings.Join(roles, ",")), &users)
	return users, err
}

// ReadTokens implements application.ReadAccess.
func (c *Client) ReadTokens(ctx context.Context) (map[uuid.UUID]string, error) {
	var issued []struct {
		TenantID    uuid.UUID `json:"tenant_id"`
		AccessToken string    `json:"access_token"`
	}
	if err := c.call(ctx, http.MethodPost, "/read-tokens", &issued); err != nil {
		return nil, err
	}
	tokens := make(map[uuid.UUID]string, len(issued))
	for _, entry := range issued {
		tokens[entry.TenantID] = entry.AccessToken
	}
	return tokens, nil
}

func (c *Client) call(ctx context.Context, method, path string, target any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, nil)
	if err != nil {
		return fmt.Errorf("create auth request: %w", err)
	}
	req.Header.Set("X-Service-Credential", c.credential)
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ask auth service: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("auth service answered with status %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&struct {
		Data any `json:"data"`
	}{target}); err != nil {
		return fmt.Errorf("read auth answer: %w", err)
	}
	return nil
}

var _ domain.RecipientDirectory = (*Client)(nil)
