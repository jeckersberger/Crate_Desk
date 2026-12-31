// Package reportingclient liest Auswertungen für die täglichen Hinweise.
package reportingclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type Client struct {
	base string
	http *http.Client
}

// New: Die Auswertung fragt selbst zwei weitere Dienste, daher die längere Frist.
func New(baseURL string) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 30 * time.Second}}
}

// OverdueReturns implements application.OverdueReturns.
func (c *Client) OverdueReturns(ctx context.Context, token string) ([]domain.OverdueReturn, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/reporting/overdue-returns", nil)
	if err != nil {
		return nil, fmt.Errorf("create reporting request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask reporting service: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reporting service answered with status %d", res.StatusCode)
	}
	var answer struct {
		Data []domain.OverdueReturn `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("read reporting answer: %w", err)
	}
	return answer.Data, nil
}
