// Package imapinbox reads new messages from a mailbox without changing it:
// the INBOX is opened read-only (EXAMINE) and bodies are fetched with PEEK.
package imapinbox

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"slices"
	"strconv"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"

	"github.com/jeckersberger/EquipFlow/pkg/common/netguard"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

const (
	// maxMessageBytes is the largest message imported with its content.
	maxMessageBytes = 20 << 20
	// maxChunkBytes limits how much one Fetch call keeps in memory.
	maxChunkBytes = 25 << 20
	// maxSessionBytes stops servers that send endless data.
	maxSessionBytes = 400 << 20
	// inbox is the only folder that is read.
	inbox = "INBOX"
)

type Client struct {
	Dial    func(ctx context.Context, network, address string) (net.Conn, error)
	RootCAs *x509.CertPool
}

type session struct {
	client *client.Client
	stop   func() bool
	conn   net.Conn
	status *imap.MailboxStatus
}

func fail(code string) error { return &domain.InboxError{Code: code} }

// Open connects, encrypts, signs in and opens the INBOX read-only. The
// connection is closed as soon as ctx ends.
func (c *Client) Open(ctx context.Context, settings domain.MailboxSettings, password string) (domain.InboxSession, error) {
	conn, err := c.Dial(ctx, "tcp", net.JoinHostPort(settings.IMAPHost, strconv.Itoa(settings.IMAPPort)))
	if errors.Is(err, netguard.ErrBlocked) {
		return nil, fail("address_blocked")
	}
	if err != nil {
		return nil, fail("connect_failed")
	}
	limited := &limitedConn{Conn: conn, remaining: maxSessionBytes}
	s := &session{conn: limited, stop: context.AfterFunc(ctx, func() { _ = conn.Close() })}
	if code := s.signIn(ctx, settings, password, c.RootCAs); code != "" {
		s.stop()
		_ = conn.Close()
		return nil, fail(code)
	}
	return s, nil
}

func (s *session) signIn(ctx context.Context, settings domain.MailboxSettings, password string, roots *x509.CertPool) string {
	tlsConfig := &tls.Config{ServerName: settings.IMAPHost, MinVersion: tls.VersionTLS12, RootCAs: roots}
	conn := s.conn
	if settings.IMAPTLSMode == domain.TLSImplicit {
		secure := tls.Client(conn, tlsConfig)
		if secure.HandshakeContext(ctx) != nil {
			return "tls_failed"
		}
		conn = &guardedConn{Conn: secure}
	}
	imapClient, err := client.New(conn)
	if err != nil {
		return "greeting_failed"
	}
	// Server replies may contain private data and must not reach the log.
	imapClient.ErrorLog = log.New(io.Discard, "", 0)
	s.client = imapClient
	if settings.IMAPTLSMode != domain.TLSImplicit {
		if ok, supportErr := imapClient.SupportStartTLS(); supportErr != nil || !ok || imapClient.State() != imap.NotAuthenticatedState {
			return "tls_required"
		}
		if imapClient.StartTLS(tlsConfig) != nil {
			return "tls_failed"
		}
		if imapClient.Upgrade(func(secure net.Conn) (net.Conn, error) { return &guardedConn{Conn: secure}, nil }) != nil {
			return "tls_failed"
		}
	}
	if err = imapClient.Login(settings.Username, password); err != nil {
		if s.lost(ctx) {
			return "connection_lost"
		}
		return "authentication_failed"
	}
	if s.status, err = imapClient.Select(inbox, true); err != nil {
		return "inbox_unavailable"
	}
	return ""
}

func (s *session) lost(ctx context.Context) bool {
	select {
	case <-s.client.LoggedOut():
		return true
	default:
		return ctx.Err() != nil
	}
}

func (s *session) UIDValidity() uint32 { return s.status.UidValidity }

func (s *session) NewUIDs(lastUID, initialLimit uint32) ([]uint32, error) {
	if s.status.Messages == 0 {
		return nil, nil
	}
	set := new(imap.SeqSet)
	byUID := lastUID > 0
	if byUID {
		if lastUID == ^uint32(0) {
			return nil, nil
		}
		set.AddRange(lastUID+1, 0)
	} else {
		first := uint32(1)
		if s.status.Messages > initialLimit {
			first = s.status.Messages - initialLimit + 1
		}
		set.AddRange(first, 0)
	}
	fetched, err := s.collect(byUID, set, []imap.FetchItem{imap.FetchUid})
	if err != nil {
		return nil, err
	}
	uids := make([]uint32, 0, len(fetched))
	for _, m := range fetched {
		// "n:*" always returns the last message, even below n.
		if m.Uid > lastUID {
			uids = append(uids, m.Uid)
		}
	}
	slices.Sort(uids)
	return slices.Compact(uids), nil
}

// Fetch loads messages in order until the memory limit is reached. Callers
// continue with the UIDs after the last returned message.
func (s *session) Fetch(uids []uint32) ([]*domain.MailMessage, error) {
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	overview, err := s.collect(true, set, []imap.FetchItem{imap.FetchUid, imap.FetchRFC822Size, imap.FetchInternalDate, imap.FetchFlags})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(overview, func(a, b *imap.Message) int { return int(int64(a.Uid) - int64(b.Uid)) })
	result := make([]*domain.MailMessage, 0, len(overview))
	total := uint64(0)
	for _, meta := range overview {
		if !slices.Contains(uids, meta.Uid) {
			continue
		}
		if len(result) > 0 && total+uint64(min(meta.Size, maxMessageBytes)) > maxChunkBytes {
			break
		}
		total += uint64(meta.Size)
		message, fetchErr := s.fetchOne(meta)
		if fetchErr != nil {
			return nil, fetchErr
		}
		if message != nil {
			result = append(result, message)
		}
	}
	return result, nil
}

func (s *session) fetchOne(meta *imap.Message) (*domain.MailMessage, error) {
	section := &imap.BodySectionName{Peek: true}
	truncated := meta.Size > maxMessageBytes
	if truncated {
		section.Specifier = imap.HeaderSpecifier
	}
	set := new(imap.SeqSet)
	set.AddNum(meta.Uid)
	fetched, err := s.collect(true, set, []imap.FetchItem{imap.FetchUid, section.FetchItem()})
	if err != nil {
		return nil, err
	}
	for _, m := range fetched {
		literal := m.GetBody(section)
		if m.Uid != meta.Uid || literal == nil {
			continue
		}
		raw := new(bytes.Buffer)
		if _, err = raw.ReadFrom(literal); err != nil {
			return nil, fail("connection_lost")
		}
		message := parseMessage(raw.Bytes(), meta.InternalDate)
		message.UID = meta.Uid
		message.IsTruncated = truncated
		message.IsRead = slices.Contains(meta.Flags, imap.SeenFlag)
		return message, nil
	}
	return nil, nil // Deleted on the server in the meantime.
}

func (s *session) collect(byUID bool, set *imap.SeqSet, items []imap.FetchItem) ([]*imap.Message, error) {
	messages := make(chan *imap.Message, 16)
	done := make(chan error, 1)
	go func() {
		if byUID {
			done <- s.client.UidFetch(set, items, messages)
			return
		}
		done <- s.client.Fetch(set, items, messages)
	}()
	var result []*imap.Message
	for m := range messages {
		result = append(result, m)
	}
	if <-done != nil {
		return nil, fail("connection_lost")
	}
	return result, nil
}

func (s *session) Close() {
	defer s.stop()
	_ = s.client.Logout()
	_ = s.conn.Close()
}

// limitedConn ends the connection after a fixed amount of received data.
type limitedConn struct {
	net.Conn
	remaining int64
}

func (c *limitedConn) Read(p []byte) (int, error) {
	if c.remaining <= 0 {
		return 0, errors.New("imapinbox: server sent too much data")
	}
	n, err := c.Conn.Read(p)
	c.remaining -= int64(n)
	return n, err
}
