package clients

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
)

// Mailer versendet über den Notification-Dienst.
type Mailer struct {
	baseURL string
	client  *http.Client
}

// NewMailer erzeugt den Versand.
func NewMailer(baseURL string) *Mailer {
	return &Mailer{baseURL: baseURL, client: &http.Client{Timeout: 45 * time.Second}}
}

type wireAttachment struct {
	Filename string `json:"filename"`
	Data     string `json:"data"`
	MimeType string `json:"mime_type"`
}

type wireMail struct {
	To          string           `json:"to"`
	Subject     string           `json:"subject"`
	HTMLBody    string           `json:"html_body"`
	Attachments []wireAttachment `json:"attachments"`
}

func mailError(message string) error {
	return apperrors.New("MAIL_FAILED", message, http.StatusBadGateway)
}

// Send liefert nur dann nil, wenn der Mailserver die Nachricht angenommen hat.
func (m *Mailer) Send(ctx context.Context, authorization string, message application.Mail) error {
	payload := wireMail{To: message.To, Subject: message.Subject, HTMLBody: message.HTML, Attachments: []wireAttachment{}}
	for _, attachment := range message.Attachments {
		payload.Attachments = append(payload.Attachments, wireAttachment{attachment.Filename, base64.StdEncoding.EncodeToString(attachment.Data), first(attachment.MimeType, "application/pdf")})
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal mail: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.baseURL+"/api/v1/email/send", bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("create mail request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authorization)
	resp, err := m.client.Do(req)
	if err != nil {
		return mailError("Der E-Mail-Dienst ist nicht erreichbar. Ob die Nachricht versendet wurde, ist unklar.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&envelope)
	switch envelope.Error.Code {
	case "configuration_unavailable", "password_unavailable":
		return mailError("Der E-Mail-Versand ist nicht eingerichtet. Bitte die Mail-Einstellungen prüfen.")
	case "authentication_failed":
		return mailError("Die Anmeldung am Mailserver ist fehlgeschlagen.")
	case "recipient_rejected":
		return mailError("Der Mailserver hat die Empfängeradresse abgelehnt.")
	case "invalid_message":
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die E-Mail wurde als ungültig abgelehnt. Bitte die Empfängeradresse prüfen.")
	case "connection_lost":
		return mailError("Die Verbindung zum Mailserver brach ab. Ob die Nachricht versendet wurde, ist unklar.")
	default:
		return mailError("Die E-Mail konnte nicht versendet werden.")
	}
}
