package application

import (
	"bytes"
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/rs/zerolog"
	"html/template"
)

// EmailConfig remains only for source compatibility with existing test harnesses.
// Production always uses the tenant-scoped provider.
type EmailConfig struct {
	Host                           string
	Port                           int
	User, Password, From, FromName string
}
type EmailService struct {
	provider maildelivery.Provider
	sender   maildelivery.Sender
}

func NewEmailService(_ EmailConfig, _ zerolog.Logger) *EmailService {
	return &EmailService{sender: maildelivery.NewTransport()}
}
func NewTenantEmailService(provider maildelivery.Provider, sender maildelivery.Sender) *EmailService {
	return &EmailService{provider: provider, sender: sender}
}
func (s *EmailService) IsConfigured(ctx context.Context, tenant uuid.UUID) bool {
	if s.provider == nil {
		return false
	}
	c, _, err := s.provider.ConfigForTenant(ctx, tenant)
	return err == nil && maildelivery.ValidateConfig(c) == nil
}

type SendRequest struct {
	To, Subject, HTMLBody string
	Attachments           []EmailAttachment
}
type EmailAttachment struct {
	Filename string
	Data     []byte
	MimeType string
}

func (s *EmailService) Send(ctx context.Context, tenant uuid.UUID, req SendRequest) maildelivery.Outcome {
	if s.provider == nil {
		return maildelivery.Outcome{Status: "failure", Code: "configuration_unavailable"}
	}
	c, _, err := s.provider.ConfigForTenant(ctx, tenant)
	if err != nil {
		return maildelivery.Outcome{Status: "failure", Code: "configuration_unavailable"}
	}
	m := maildelivery.Message{To: req.To, Subject: req.Subject, HTMLBody: req.HTMLBody, MessageID: uuid.NewString() + "@cratedesk.invalid"}
	for _, a := range req.Attachments {
		m.Attachments = append(m.Attachments, maildelivery.Attachment{Filename: a.Filename, MIMEType: a.MimeType, Data: a.Data})
	}
	return s.sender.Send(ctx, c, m)
}

// InvoiceEmailData holds data for rendering invoice email templates.
type InvoiceEmailData struct {
	CompanyName   string
	CustomerName  string
	InvoiceNumber string
	InvoiceDate   string
	DueDate       string
	TotalGross    string
	InvoiceType   string
}

// RenderInvoiceEmail renders the HTML body for an invoice email.
func RenderInvoiceEmail(data InvoiceEmailData) (string, error) {
	tmpl := `<!DOCTYPE html>
<html>
<head><meta charset="utf-8"></head>
<body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif; max-width: 600px; margin: 0 auto; padding: 20px; color: #333;">
  <div style="border-bottom: 3px solid #005ab6; padding-bottom: 16px; margin-bottom: 24px;">
    <h2 style="margin: 0; color: #005ab6;">{{.CompanyName}}</h2>
  </div>

  <p>Sehr geehrte/r {{.CustomerName}},</p>

  {{if eq .InvoiceType "invoice"}}
  <p>anbei erhalten Sie unsere Rechnung <strong>{{.InvoiceNumber}}</strong> vom {{.InvoiceDate}}.</p>
  {{else if eq .InvoiceType "credit_note"}}
  <p>anbei erhalten Sie unsere Gutschrift <strong>{{.InvoiceNumber}}</strong> vom {{.InvoiceDate}}.</p>
  {{else}}
  <p>anbei erhalten Sie das Dokument <strong>{{.InvoiceNumber}}</strong> vom {{.InvoiceDate}}.</p>
  {{end}}

  <div style="background: #f8f9fa; border-radius: 8px; padding: 16px; margin: 20px 0;">
    <table style="width: 100%; border-collapse: collapse;">
      <tr>
        <td style="padding: 4px 0; color: #666;">Rechnungsnummer:</td>
        <td style="padding: 4px 0; font-weight: bold; text-align: right;">{{.InvoiceNumber}}</td>
      </tr>
      <tr>
        <td style="padding: 4px 0; color: #666;">Rechnungsdatum:</td>
        <td style="padding: 4px 0; text-align: right;">{{.InvoiceDate}}</td>
      </tr>
      <tr>
        <td style="padding: 4px 0; color: #666;">Faellig bis:</td>
        <td style="padding: 4px 0; text-align: right;">{{.DueDate}}</td>
      </tr>
      <tr style="border-top: 1px solid #ddd;">
        <td style="padding: 8px 0 4px; font-weight: bold;">Gesamtbetrag:</td>
        <td style="padding: 8px 0 4px; font-weight: bold; text-align: right; font-size: 1.2em; color: #005ab6;">{{.TotalGross}}</td>
      </tr>
    </table>
  </div>

  <p>Die Rechnung finden Sie als PDF im Anhang.</p>

  <p>Bei Fragen stehen wir Ihnen gerne zur Verfuegung.</p>

  <p>Mit freundlichen Gruessen<br>
  <strong>{{.CompanyName}}</strong></p>

  <div style="border-top: 1px solid #eee; padding-top: 12px; margin-top: 24px; font-size: 12px; color: #999;">
    Diese E-Mail wurde automatisch von CrateDesk generiert.
  </div>
</body>
</html>`

	t, err := template.New("invoice_email").Parse(tmpl)
	if err != nil {
		return "", fmt.Errorf("parse email template: %w", err)
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute email template: %w", err)
	}

	return buf.String(), nil
}
