// Package notify übergibt Hinweise an den Benachrichtigungsdienst. Dort entscheidet
// sich, wer sie bekommt: abhängig von Rolle, Firmen- und Benutzereinstellung.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Message ist ein Hinweis. Dieselbe ID wird nur einmal zugestellt, eine Wiederholung
// ist also gefahrlos. Ohne UserID geht er an alle, für die seine Art vorgesehen ist.
type Message struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"tenant_id"`
	UserID        *uuid.UUID `json:"user_id,omitempty"`
	Type          string     `json:"type"`
	Title         string     `json:"title"`
	Text          string     `json:"message"`
	ReferenceID   *uuid.UUID `json:"reference_id,omitempty"`
	ReferenceType string     `json:"reference_type,omitempty"`
}

// ID bildet aus den Teilen immer dieselbe Kennung.
func ID(parts ...string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("cratedesk-notify\x00"+strings.Join(parts, "\x00")))
}

// Sender stellt einen Hinweis zu.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

type Client struct {
	url, credential string
	http            *http.Client
}

func New(baseURL, credential string) *Client {
	return &Client{url: strings.TrimRight(baseURL, "/") + "/internal/v1/notifications", credential: credential, http: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// FromEnv liest NOTIFICATION_BASE_URL und NOTIFICATION_SERVICE_CREDENTIAL. Ohne
// Dienstschlüssel ist das Ergebnis nil: Dann gibt es keine Hinweise.
func FromEnv() *Client {
	credential := os.Getenv("NOTIFICATION_SERVICE_CREDENTIAL")
	if credential == "" {
		return nil
	}
	base := os.Getenv("NOTIFICATION_BASE_URL")
	if base == "" {
		base = "http://cratedesk-notification:8015"
	}
	return New(base, credential)
}

// Send implements Sender.
func (c *Client) Send(ctx context.Context, m Message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode notification: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create notification request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Service-Credential", c.credential)
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated && res.StatusCode != http.StatusOK {
		return fmt.Errorf("notification service answered with status %d", res.StatusCode)
	}
	return nil
}

// List zählt höchstens max Namen auf und nennt die Zahl der übrigen.
func List(names []string, max int) string {
	if len(names) <= max {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s und %d weitere", strings.Join(names[:max], ", "), len(names)-max)
}
