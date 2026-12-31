package maildelivery

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/netguard"
)

// Transport never retries. Acceptance after an interrupted DATA exchange is unknown.
type Transport struct {
	Timeout time.Duration
	RootCAs *x509.CertPool
	// Dial replaces the default dialer, e.g. to restrict user-chosen hosts.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

func NewTransport() *Transport { return &Transport{Timeout: 20 * time.Second} }

// NewGuardedTransport refuses internal destinations: the host is chosen by the
// tenant. allowedNetworks lists exceptions (see netguard.New).
func NewGuardedTransport(allowedNetworks string) (*Transport, error) {
	guard, err := netguard.New(allowedNetworks, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("MAIL_ALLOWED_PRIVATE_NETWORKS: %w", err)
	}
	return &Transport{Timeout: 20 * time.Second, Dial: guard.DialContext}, nil
}

func (t *Transport) context(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := t.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 20 * time.Second
	}
	return context.WithTimeout(ctx, timeout)
}

// Verify connects, secures and authenticates without transmitting a message.
func (t *Transport) Verify(ctx context.Context, c Config) Outcome {
	if ValidateConfig(c) != nil {
		return Outcome{"failure", "invalid_configuration"}
	}
	ctx, cancel := t.context(ctx)
	defer cancel()
	client, closeAll, code := t.open(ctx, c)
	defer closeAll()
	if code != "" {
		return Outcome{"failure", code}
	}
	if client.Noop() != nil {
		return Outcome{"failure", "connection_lost"}
	}
	_ = client.Quit()
	return Outcome{"accepted", "login_ok"}
}

func (t *Transport) Send(ctx context.Context, c Config, m Message) Outcome {
	data, recipients, err := BuildMessage(c, m)
	if err != nil {
		return Outcome{"failure", "invalid_message"}
	}
	ctx, cancel := t.context(ctx)
	defer cancel()
	client, closeAll, code := t.open(ctx, c)
	defer closeAll()
	if code != "" {
		return Outcome{"failure", code}
	}
	if client.Mail(c.SenderEmail) != nil {
		return Outcome{"failure", "sender_rejected"}
	}
	for _, to := range recipients {
		if client.Rcpt(to) != nil {
			return Outcome{"failure", "recipient_rejected"}
		}
	}
	w, err := client.Data()
	if err != nil {
		return Outcome{"failure", "data_rejected"}
	}
	if _, err = w.Write(data); err != nil {
		return Outcome{"unknown", "acceptance_unknown"}
	}
	if err = w.Close(); err != nil {
		var reply *textproto.Error
		if errors.As(err, &reply) && reply.Code >= 400 {
			return Outcome{"failure", "message_rejected"}
		}
		return Outcome{"unknown", "acceptance_unknown"}
	}
	// QUIT cannot revoke the server's successful end-of-DATA acceptance.
	return Outcome{"accepted", "accepted_by_smtp"}
}

// open returns an encrypted, authenticated client or a stable failure code.
// The returned function always releases everything that was opened.
func (t *Transport) open(ctx context.Context, c Config) (*smtp.Client, func(), string) {
	dial := t.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	conn, err := dial(ctx, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)))
	if errors.Is(err, netguard.ErrBlocked) {
		return nil, func() {}, "address_blocked"
	}
	if err != nil {
		return nil, func() {}, "connect_failed"
	}
	baseConn := conn
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = baseConn.Close() })
	closeAll := func() { stop(); _ = baseConn.Close() }
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12, RootCAs: t.RootCAs}
	if c.TLSMode == "implicit" {
		secure := tls.Client(conn, tlsConfig)
		if secure.HandshakeContext(ctx) != nil {
			return nil, closeAll, "tls_failed"
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return nil, closeAll, "greeting_failed"
	}
	if c.TLSMode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return nil, closeAll, "tls_required"
		}
		if client.StartTLS(tlsConfig) != nil {
			return nil, closeAll, "tls_failed"
		}
	}
	if c.Username != "" {
		if client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)) != nil {
			return nil, closeAll, "authentication_failed"
		}
	}
	return client, closeAll, ""
}
