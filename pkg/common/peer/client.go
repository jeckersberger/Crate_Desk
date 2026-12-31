// Package peer ruft andere CrateDesk-Dienste mit dem Anmeldenachweis der angemeldeten
// Person auf. Rechte und Mandant prüft damit immer der aufgerufene Dienst selbst.
package peer

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
)

const maxAnswer = 4 << 20

// Client spricht mit genau einem Dienst. label nennt ihn in Fehlermeldungen.
type Client struct {
	baseURL, label string
	// credential weist den Dienst selbst aus, wo niemand angemeldet ist.
	credential string
	http       *http.Client
}

func New(baseURL, label string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), label: label, http: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// WithTimeout erlaubt Aufrufe, die länger als 10 Sekunden rechnen.
func (c *Client) WithTimeout(limit time.Duration) *Client {
	result, client := *c, *c.http
	client.Timeout = limit
	result.http = &client
	return &result
}

// WithCredential ruft interne Pfade mit dem gemeinsamen Dienstschlüssel auf.
func (c *Client) WithCredential(credential string) *Client {
	result := *c
	result.credential = credential
	return &result
}

// FromEnv liest die Adresse aus der Umgebung und nimmt sonst die des Docker-Netzes.
func FromEnv(name, fallback, label string) *Client {
	if value := os.Getenv(name); value != "" {
		fallback = value
	}
	return New(fallback, label)
}

// Get liest data in target und meldet die Gesamtzahl einer Liste.
func (c *Client) Get(ctx context.Context, path, authorization string, target any) (int64, error) {
	return c.do(ctx, http.MethodGet, path, authorization, nil, target)
}

// Post sendet body; target darf nil sein.
func (c *Client) Post(ctx context.Context, path, authorization string, body, target any) error {
	_, err := c.do(ctx, http.MethodPost, path, authorization, body, target)
	return err
}

// Patch ändert einen Teil; target darf nil sein.
func (c *Client) Patch(ctx context.Context, path, authorization string, body, target any) error {
	_, err := c.do(ctx, http.MethodPatch, path, authorization, body, target)
	return err
}

// Put ersetzt oder ändert einen Datensatz; target darf nil sein.
func (c *Client) Put(ctx context.Context, path, authorization string, body, target any) error {
	_, err := c.do(ctx, http.MethodPut, path, authorization, body, target)
	return err
}

// Delete entfernt einen Datensatz.
func (c *Client) Delete(ctx context.Context, path, authorization string) error {
	_, err := c.do(ctx, http.MethodDelete, path, authorization, nil, nil)
	return err
}

func (c *Client) do(ctx context.Context, method, path, authorization string, body, target any) (int64, error) {
	if authorization == "" && c.credential == "" {
		return 0, apperrors.ErrUnauthorized
	}
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return 0, apperrors.ErrBadRequest
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return 0, c.unavailable()
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if c.credential != "" {
		req.Header.Set(servicekey.Header, c.credential)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return 0, c.unavailable()
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent && target == nil {
		return 0, nil
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
		Meta *struct {
			Total int64 `json:"total"`
		} `json:"meta"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	// Eine Antwort ohne Umschlag stammt nicht vom Dienst selbst.
	if json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&envelope) != nil {
		return 0, c.unavailable()
	}
	if res.StatusCode >= 400 && res.StatusCode < 500 && envelope.Error != nil && envelope.Error.Message != "" {
		return 0, apperrors.New(envelope.Error.Code, envelope.Error.Message, res.StatusCode)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || envelope.Error != nil {
		return 0, c.unavailable()
	}
	if target != nil {
		if len(envelope.Data) == 0 || json.Unmarshal(envelope.Data, target) != nil {
			return 0, c.unavailable()
		}
	}
	if envelope.Meta != nil {
		return envelope.Meta.Total, nil
	}
	return 0, nil
}

func (c *Client) unavailable() error {
	return apperrors.New("PEER_UNAVAILABLE", c.label+" ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
}
