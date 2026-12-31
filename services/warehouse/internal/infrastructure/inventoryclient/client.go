// Package inventoryclient asks the inventory service about stock on places.
package inventoryclient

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
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// Client implements domain.StockReader over HTTP with the caller's token.
type Client struct {
	base string
	http *http.Client
}

// New creates a client for the inventory service at base.
func New(base string) *Client {
	return &Client{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 8 * time.Second}}
}

// PlaceStock returns how much lies on, or is on its way to, the places.
func (c *Client) PlaceStock(ctx context.Context, authorization string, places []uuid.UUID) (domain.PlaceStock, error) {
	var none domain.PlaceStock
	body, err := json.Marshal(map[string]any{"location_ids": places})
	if err != nil {
		return none, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v1/equipment/place-stock", bytes.NewReader(body))
	if err != nil {
		return none, err
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return none, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return none, fmt.Errorf("inventory answered with %d", res.StatusCode)
	}
	var envelope struct {
		Data *domain.PlaceStock `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope); err != nil {
		return none, err
	}
	if envelope.Data == nil {
		return none, fmt.Errorf("inventory answered without data")
	}
	return *envelope.Data, nil
}
