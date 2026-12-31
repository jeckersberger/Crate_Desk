package maildelivery

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Config struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	SenderName  string `json:"sender_name"`
	SenderEmail string `json:"sender_email"`
	BCCEmail    string `json:"bcc_email"`
	TLSMode     string `json:"tls_mode"`
}

type PublicConfig struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	SenderName  string `json:"sender_name"`
	SenderEmail string `json:"sender_email"`
	BCCEmail    string `json:"bcc_email"`
	TLSMode     string `json:"tls_mode"`
	PasswordSet bool   `json:"password_set"`
	Revision    int64  `json:"revision"`
	Configured  bool   `json:"configured"`
}

type SaveConfig struct {
	ExpectedRevision int64  `json:"expected_revision"`
	Host             string `json:"host"`
	Port             int    `json:"port"`
	Username         string `json:"username"`
	SenderName       string `json:"sender_name"`
	SenderEmail      string `json:"sender_email"`
	BCCEmail         string `json:"bcc_email"`
	TLSMode          string `json:"tls_mode"`
	PasswordAction   string `json:"password_action"`
	Password         string `json:"password,omitempty"`
}

type TestCommand struct {
	OperationID      uuid.UUID `json:"operation_id"`
	ExpectedRevision int64     `json:"expected_revision"`
	To               string    `json:"to"`
}

type TestResult struct {
	OperationID uuid.UUID `json:"operation_id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	ActorID     uuid.UUID `json:"actor_id"`
	Revision    int64     `json:"revision"`
	To          string    `json:"to"`
	Status      string    `json:"status"`
	Code        string    `json:"code"`
	AttemptedAt time.Time `json:"attempted_at"`
}

type Attachment struct {
	Filename, MIMEType string
	Data               []byte
}
type Message struct {
	To, Subject, HTMLBody, TextBody, MessageID string
	Attachments                                []Attachment
	// AdditionalTo and Cc extend the primary recipient. InReplyTo and
	// References contain message IDs without angle brackets.
	AdditionalTo, Cc []string
	InReplyTo        string
	References       []string
}
type Outcome struct {
	Status string `json:"status"`
	Code   string `json:"code"`
}
type Sender interface {
	Send(context.Context, Config, Message) Outcome
}
type Provider interface {
	ConfigForTenant(context.Context, uuid.UUID) (Config, int64, error)
}

func (c Config) Public(revision int64) PublicConfig {
	return PublicConfig{Host: c.Host, Port: c.Port, Username: c.Username, SenderName: c.SenderName, SenderEmail: c.SenderEmail, BCCEmail: c.BCCEmail, TLSMode: c.TLSMode, PasswordSet: c.Password != "", Revision: revision, Configured: ValidateConfig(c) == nil}
}
