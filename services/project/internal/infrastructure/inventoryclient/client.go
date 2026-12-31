// Package inventoryclient reads availability from the inventory service with the
// caller's own authorization.
package inventoryclient

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func unavailable() error {
	return apperrors.New("AVAILABILITY_UNAVAILABLE", "Die Verfügbarkeit konnte nicht geprüft werden", http.StatusServiceUnavailable)
}

type forecast struct {
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name"`
	Available     *int64    `json:"available"`
	BufferHours   int       `json:"buffer_hours"`
}

// Forecast returns how many units are free all the time in [start, end).
// The preparation time after the return belongs to the period as well.
func (c *Client) Forecast(ctx context.Context, auth string, equipment uuid.UUID, start, end time.Time, quantity int) (*domain.StockForecast, error) {
	result, err := c.check(ctx, auth, equipment, start, end, quantity)
	if err != nil {
		return nil, err
	}
	if result.BufferHours > 0 {
		extended, err := c.check(ctx, auth, equipment, start, rental.AfterBuffer(end, time.Duration(result.BufferHours)*time.Hour), quantity)
		if err != nil {
			return nil, err
		}
		if *extended.Available < *result.Available {
			result = extended
		}
	}
	return &domain.StockForecast{EquipmentName: result.EquipmentName, Available: *result.Available}, nil
}

// Allocate asks which items could serve the articles from start to end.
func (c *Client) Allocate(ctx context.Context, auth, from, until string, lines []domain.ArticleLine) ([]domain.ArticleAnswer, error) {
	body, err := json.Marshal(map[string]any{"start_date": from, "end_date": until, "lines": lines})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/equipment-articles/quote", bytes.NewReader(body))
	if err != nil {
		return nil, unavailable()
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, unavailable()
	}
	defer resp.Body.Close()
	var envelope struct {
		Data *struct {
			Lines []domain.ArticleAnswer `json:"lines"`
		} `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&envelope) != nil || envelope.Data == nil {
		return nil, unavailable()
	}
	return envelope.Data.Lines, nil
}

func (c *Client) check(ctx context.Context, auth string, equipment uuid.UUID, start, end time.Time, quantity int) (*forecast, error) {
	body, err := json.Marshal(map[string]any{
		"equipment_id": equipment, "quantity": quantity,
		"start_date": start.UTC().Format(time.RFC3339), "end_date": end.UTC().Format(time.RFC3339),
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/equipment/availability-check", bytes.NewReader(body))
	if err != nil {
		return nil, unavailable()
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, unavailable()
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, apperrors.ErrNotFound
	}
	var envelope struct {
		Data *forecast `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&envelope) != nil ||
		envelope.Data == nil || envelope.Data.EquipmentID != equipment || envelope.Data.Available == nil {
		return nil, unavailable()
	}
	return envelope.Data, nil
}
