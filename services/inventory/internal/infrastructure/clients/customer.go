// Package clients fragt andere Dienste im Namen des angemeldeten Benutzers ab.
package clients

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

var errCustomerUnavailable = apperrors.New("REFERENCE_UNAVAILABLE", "Die Kundenverwaltung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)

// CustomerClient liest den festen Kundenrabatt aus dem Kundendienst.
type CustomerClient struct {
	baseURL string
	client  *http.Client
}

func NewCustomerClient(baseURL string) *CustomerClient {
	return &CustomerClient{baseURL: strings.TrimRight(baseURL, "/"), client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// CustomerDiscount liefert den Rabatt in Basispunkten; fremde Kunden gelten als unbekannt.
func (c *CustomerClient) CustomerDiscount(ctx context.Context, authorization string, tenantID uuid.UUID, customerID uuid.UUID) (int64, error) {
	unknown := apperrors.Wrap(apperrors.ErrNotFound, "Diesen Kunden gibt es nicht (mehr). Bitte neu auswählen.")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v1/customers/"+customerID.String(), nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Authorization", authorization)
	answer, err := c.client.Do(request)
	if err != nil {
		return 0, errCustomerUnavailable
	}
	defer answer.Body.Close()
	switch answer.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return 0, unknown
	case http.StatusUnauthorized, http.StatusForbidden:
		return 0, apperrors.ErrForbidden
	default:
		return 0, errCustomerUnavailable
	}
	var envelope struct {
		Data struct {
			ID         uuid.UUID `json:"id"`
			TenantID   uuid.UUID `json:"tenant_id"`
			DiscountBP int64     `json:"discount_bp"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(answer.Body, 1<<20)).Decode(&envelope); err != nil {
		return 0, errCustomerUnavailable
	}
	if envelope.Data.ID != customerID || envelope.Data.TenantID != tenantID {
		return 0, unknown
	}
	if envelope.Data.DiscountBP < 0 || envelope.Data.DiscountBP > 10_000 {
		return 0, errCustomerUnavailable
	}
	return envelope.Data.DiscountBP, nil
}
