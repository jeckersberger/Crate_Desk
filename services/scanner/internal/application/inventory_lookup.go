package application

import (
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

const codeAmbiguous = "SCAN_AMBIGUOUS"

// foundEquipment is the answer of the inventory; Raw is passed on unchanged.
type foundEquipment struct {
	Raw      json.RawMessage `json:"-"`
	ID       uuid.UUID       `json:"id"`
	TenantID uuid.UUID       `json:"tenant_id"`
	Name     string          `json:"name"`
}

// findEquipment looks up a scanned code with the rights of the signed-in person.
// Codes of borrowed devices may collide with own ones: a project settles that if
// only one of them belongs to it, otherwise the error names the candidates.
func findEquipment(ctx context.Context, inventoryURL, auth, identifier, kind string, project *uuid.UUID) (*foundEquipment, error) {
	if !strings.HasPrefix(auth, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")) == "" {
		return nil, apperrors.ErrUnauthorized
	}
	unavailable := apperrors.New("INVENTORY_UNAVAILABLE", "Geräte konnten nicht abgefragt werden. Bitte erneut versuchen.", http.StatusServiceUnavailable)
	base, err := url.Parse(strings.TrimRight(inventoryURL, "/"))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, unavailable
	}
	query := url.Values{}
	if kind != "" {
		query.Set("kind", kind)
	}
	if project != nil {
		query.Set("project_id", project.String())
	}
	endpoint := base.String() + "/api/v1/scan/resolve/" + url.PathEscape(identifier)
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, unavailable
	}
	req.Header.Set("Authorization", auth)
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, unavailable
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	invalid := apperrors.New("INVENTORY_INVALID_RESPONSE", "Ungültige Antwort der Geräteverwaltung", http.StatusBadGateway)
	if err != nil || len(body) > 1<<20 {
		return nil, invalid
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, apperrors.ErrNotFound
	case http.StatusUnauthorized:
		return nil, apperrors.ErrUnauthorized
	case http.StatusForbidden:
		return nil, apperrors.ErrForbidden
	case http.StatusBadRequest:
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Kennung konnte nicht verarbeitet werden")
	case http.StatusConflict:
		return nil, ambiguous(body)
	case http.StatusOK:
	default:
		return nil, unavailable
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	found := &foundEquipment{}
	if json.Unmarshal(body, &envelope) != nil || json.Unmarshal(envelope.Data, found) != nil || found.ID == uuid.Nil {
		return nil, invalid
	}
	found.Raw = envelope.Data
	return found, nil
}

// ambiguous passes on which devices share a code, so that a person can choose.
func ambiguous(body []byte) error {
	var answer struct {
		Error struct {
			Code    string          `json:"code"`
			Message string          `json:"message"`
			Details json.RawMessage `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &answer) != nil || answer.Error.Code != codeAmbiguous || len(answer.Error.Details) == 0 {
		return apperrors.Wrap(apperrors.ErrConflict, "Kennung ist nicht eindeutig. Barcode oder RFID gezielt lesen.")
	}
	err := apperrors.New(codeAmbiguous, answer.Error.Message, http.StatusConflict)
	err.Details = answer.Error.Details
	return err
}
