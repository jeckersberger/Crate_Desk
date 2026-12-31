// Package references spricht mit den Diensten, denen Geräte und Crew gehören.
package references

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

type Client struct {
	inventoryURL string
	crewURL      string
	http         *http.Client
}

func NewClient(inventoryURL, crewURL string) *Client {
	return &Client{
		inventoryURL: strings.TrimRight(inventoryURL, "/"),
		crewURL:      strings.TrimRight(crewURL, "/"),
		http: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type call struct {
	method, url, authorization string
	body                       any
	// notFound und unavailable sind die Fehler des angesprochenen Dienstes.
	notFound, unavailable error
	// meta nimmt bei Listen die Seitenangaben auf.
	meta any
}

// do sendet die Anfrage und liest bei Erfolg das Feld data nach target.
func (c *Client) do(ctx context.Context, in call, target any) error {
	var body io.Reader
	if in.body != nil {
		raw, err := json.Marshal(in.body)
		if err != nil {
			return in.unavailable
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, in.method, in.url, body)
	if err != nil {
		return in.unavailable
	}
	req.Header.Set("Authorization", in.authorization)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return in.unavailable
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return in.unavailable
	}
	if res.StatusCode == http.StatusNoContent && target == nil {
		return nil
	}
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Meta  json.RawMessage `json:"meta"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	// Antworten ohne Umschlag stammen nicht vom Dienst selbst, etwa bei unbekannter Adresse.
	valid := json.Unmarshal(raw, &envelope) == nil
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return apperrors.ErrUnauthorized
	case res.StatusCode == http.StatusForbidden:
		return apperrors.ErrForbidden
	case !valid:
		return in.unavailable
	case res.StatusCode == http.StatusOK || res.StatusCode == http.StatusCreated:
		if target != nil && json.Unmarshal(envelope.Data, target) != nil {
			return in.unavailable
		}
		if in.meta != nil && json.Unmarshal(envelope.Meta, in.meta) != nil {
			return in.unavailable
		}
		return nil
	case envelope.Error == nil:
		return in.unavailable
	case res.StatusCode == http.StatusNotFound:
		return in.notFound
	case res.StatusCode == http.StatusConflict || res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnprocessableEntity:
		return domain.HoldRejected(envelope.Error.Message)
	}
	return in.unavailable
}

func (c *Client) inventory(ctx context.Context, method, authorization string, equipmentID uuid.UUID, path string, body, target any) error {
	return c.do(ctx, call{
		method: method, url: c.inventoryURL + "/api/v1/equipment/" + equipmentID.String() + path, authorization: authorization, body: body,
		notFound: domain.ErrEquipmentNotFound, unavailable: domain.ErrInventoryUnavailable,
	}, target)
}

func (c *Client) Equipment(ctx context.Context, authorization string, tenantID, id uuid.UUID) (*domain.Equipment, error) {
	var found struct {
		ID       uuid.UUID `json:"id"`
		TenantID uuid.UUID `json:"tenant_id"`
		Quantity *int      `json:"quantity_total"`
	}
	if err := c.inventory(ctx, http.MethodGet, authorization, id, "", nil, &found); err != nil {
		return nil, err
	}
	if found.ID != id || found.TenantID != tenantID {
		return nil, domain.ErrEquipmentNotFound
	}
	// Ohne Menge ließe sich nicht der ganze Bestand sperren.
	if found.Quantity == nil {
		return nil, domain.ErrInventoryUnavailable
	}
	return &domain.Equipment{ID: id, Quantity: *found.Quantity}, nil
}

func (c *Client) Member(ctx context.Context, authorization string, tenantID, id uuid.UUID) error {
	var found struct {
		ID       uuid.UUID `json:"id"`
		TenantID uuid.UUID `json:"tenant_id"`
	}
	err := c.do(ctx, call{
		method: http.MethodGet, url: c.crewURL + "/api/v1/crew/" + id.String(), authorization: authorization,
		notFound: domain.ErrCrewNotFound, unavailable: domain.ErrCrewUnavailable,
	}, &found)
	if err == nil && (found.ID != id || found.TenantID != tenantID) {
		return domain.ErrCrewNotFound
	}
	return err
}

type holdBody struct {
	Source   string `json:"source"`
	Quantity int    `json:"quantity"`
	Reason   string `json:"reason"`
}

func (c *Client) PlaceHold(ctx context.Context, authorization string, hold domain.Hold) error {
	return c.inventory(ctx, http.MethodPut, authorization, hold.EquipmentID, "/holds/"+hold.ReferenceID.String(),
		holdBody{Source: hold.Source, Quantity: hold.Quantity, Reason: hold.Reason}, nil)
}

func (c *Client) ReleaseHold(ctx context.Context, authorization string, equipmentID, referenceID uuid.UUID) error {
	err := c.inventory(ctx, http.MethodDelete, authorization, equipmentID, "/holds/"+referenceID.String(), nil, nil)
	if errors.Is(err, domain.ErrEquipmentNotFound) {
		return nil // Eine nicht vorhandene Sperre ist aufgehoben.
	}
	return err
}

func (c *Client) ListHolds(ctx context.Context, authorization string, equipmentID uuid.UUID) ([]domain.Hold, error) {
	var found []holdRow
	if err := c.inventory(ctx, http.MethodGet, authorization, equipmentID, "/holds", nil, &found); err != nil {
		return nil, err
	}
	return toHolds(equipmentID, found), nil
}

type holdRow struct {
	ReferenceID uuid.UUID `json:"reference_id"`
	holdBody
}

func toHolds(equipmentID uuid.UUID, rows []holdRow) []domain.Hold {
	holds := make([]domain.Hold, 0, len(rows))
	for _, row := range rows {
		holds = append(holds, domain.Hold{EquipmentID: equipmentID, ReferenceID: row.ReferenceID, Source: row.Source, Quantity: row.Quantity, Reason: row.Reason})
	}
	return holds
}

// ListAllHolds liest die Geräteliste mit aktiven Sperren. Ändert sie sich während
// des Blätterns, gilt sie als nicht lesbar, damit keine Sperre übersehen wird.
func (c *Client) ListAllHolds(ctx context.Context, authorization string) ([]domain.Hold, error) {
	holds, seen := []domain.Hold{}, map[uuid.UUID]bool{}
	for page, total := 1, int64(-1); int64(len(seen)) != total; page++ {
		var rows []struct {
			ID    uuid.UUID  `json:"id"`
			Holds *[]holdRow `json:"holds"`
		}
		var meta struct {
			Total int64 `json:"total"`
		}
		err := c.do(ctx, call{
			method: http.MethodGet, url: fmt.Sprintf("%s/api/v1/equipment?held=true&per_page=100&page=%d", c.inventoryURL, page), authorization: authorization,
			notFound: domain.ErrInventoryUnavailable, unavailable: domain.ErrInventoryUnavailable, meta: &meta,
		}, &rows)
		if err != nil {
			return nil, err
		}
		if total >= 0 && meta.Total != total {
			return nil, domain.ErrInventoryUnavailable
		}
		total = meta.Total
		before := len(seen)
		for _, row := range rows {
			// Ein älteres Inventar kennt weder Filter noch Sperren.
			if row.Holds == nil || len(*row.Holds) == 0 {
				return nil, domain.ErrInventoryUnavailable
			}
			if !seen[row.ID] {
				seen[row.ID] = true
				holds = append(holds, toHolds(row.ID, *row.Holds)...)
			}
		}
		if len(seen) == before && total > int64(before) {
			return nil, domain.ErrInventoryUnavailable
		}
	}
	return holds, nil
}

var (
	_ domain.Inventory = (*Client)(nil)
	_ domain.Crew      = (*Client)(nil)
)
