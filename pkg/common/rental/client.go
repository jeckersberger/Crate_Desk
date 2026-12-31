package rental

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Client forwards authenticated commands to the single rental authority.
// It does not retry mutations with a new operation ID or follow redirects.
type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *Client) Execute(ctx context.Context, authHeader string, command Command) (*Result, error) {
	var result Result
	if err := c.request(ctx, http.MethodPost, "/api/v1/rental/commands", authHeader, command, &result); err != nil {
		return nil, err
	}
	if result.OperationID != command.OperationID || result.OperationID == uuid.Nil ||
		result.Action != command.Action || result.Allocation.EquipmentID != command.EquipmentID ||
		result.Allocation.ProjectID == uuid.Nil || result.AcceptedAt.IsZero() ||
		(command.ProjectID != nil && result.Allocation.ProjectID != *command.ProjectID) {
		return nil, invalidResponse()
	}
	if command.AllocationID != nil && result.Allocation.ID != *command.AllocationID {
		return nil, invalidResponse()
	}
	if command.Action == Checkout && command.LocationID != nil && (result.FromLocationID == nil || *result.FromLocationID != *command.LocationID) {
		return nil, invalidResponse()
	}
	if command.Action == Checkout && command.SourceUnassigned && (result.FromLocationID != nil || result.StockRevision <= 0) {
		return nil, invalidResponse()
	}
	if command.Action == Checkin && command.LocationID != nil && (result.ToLocationID == nil || *result.ToLocationID != *command.LocationID) {
		return nil, invalidResponse()
	}
	return &result, nil
}

func (c *Client) ListProject(ctx context.Context, authHeader string, projectID uuid.UUID) ([]Allocation, error) {
	var allocations []Allocation
	err := c.request(ctx, http.MethodGet, "/api/v1/rental/projects/"+projectID.String()+"/equipment", authHeader, nil, &allocations)
	if err != nil {
		return nil, err
	}
	for _, allocation := range allocations {
		if allocation.ProjectID != projectID || allocation.EquipmentID == uuid.Nil || allocation.ID == uuid.Nil {
			return nil, invalidResponse()
		}
	}
	return allocations, nil
}

func (c *Client) ListEquipment(ctx context.Context, authHeader string, equipmentID uuid.UUID) ([]Allocation, error) {
	var allocations []Allocation
	err := c.request(ctx, http.MethodGet, "/api/v1/rental/equipment/"+equipmentID.String()+"/allocations", authHeader, nil, &allocations)
	if err != nil {
		return nil, err
	}
	for _, allocation := range allocations {
		if allocation.EquipmentID != equipmentID || allocation.ProjectID == uuid.Nil || allocation.ID == uuid.Nil {
			return nil, invalidResponse()
		}
	}
	return allocations, nil
}

func (c *Client) request(ctx context.Context, method, path, authHeader string, body, target any) error {
	return c.requestWithLimit(ctx, method, path, authHeader, body, target, 1<<20)
}

func (c *Client) requestWithLimit(ctx context.Context, method, path, authHeader string, body, target any, responseLimit int64) error {
	base, err := url.Parse(c.baseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return unavailable()
	}
	if authHeader == "" {
		return apperrors.ErrUnauthorized
	}
	var data []byte
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return apperrors.ErrBadRequest
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return unavailable()
	}
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return unavailable()
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 || resp.StatusCode < 200 || resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return unavailable()
	}
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, responseLimit)).Decode(&envelope); err != nil {
		return invalidResponse()
	}
	if resp.StatusCode >= 400 {
		if envelope.Error == nil || envelope.Error.Code == "" || envelope.Error.Message == "" {
			return invalidResponse()
		}
		return apperrors.New(envelope.Error.Code, envelope.Error.Message, resp.StatusCode)
	}
	if envelope.Error != nil || len(envelope.Data) == 0 || bytes.Equal(envelope.Data, []byte("null")) {
		return invalidResponse()
	}
	if err := json.Unmarshal(envelope.Data, target); err != nil {
		return invalidResponse()
	}
	return nil
}

func unavailable() error {
	return apperrors.New("RENTAL_UNAVAILABLE", "Die Bestandsbuchung ist vorübergehend nicht erreichbar. Vorgang mit derselben ID erneut senden.", http.StatusServiceUnavailable)
}

func invalidResponse() error {
	return apperrors.New("RENTAL_INVALID_RESPONSE", "Die Bestandsbuchung hat keine gültige Bestätigung geliefert. Vorgang mit derselben ID erneut senden.", http.StatusBadGateway)
}
