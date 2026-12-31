// Package mailtest runs IMAP and SMTP servers inside the test process. Tests
// must never contact real mail servers.
package mailtest

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
)

// Credentials accepted by both servers (fixed by the go-imap memory backend).
const (
	Host     = "127.0.0.1"
	Username = "username"
	Password = "password"
)

// Certificate returns a throw-away certificate for 127.0.0.1 and its root pool.
func Certificate(t testing.TB) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	s := httptest.NewTLSServer(nil)
	defer s.Close()
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	return s.TLS.Certificates[0], pool
}

// IMAPServer is an in-process server with one INBOX.
type IMAPServer struct {
	Port    int
	mu      sync.Mutex
	valid   uint32
	inbox   *memory.Mailbox
	traffic bytes.Buffer
}

// StartIMAP starts a server with an empty INBOX.
func StartIMAP(t testing.TB, certificate tls.Certificate, implicitTLS bool) *IMAPServer {
	t.Helper()
	store := memory.New()
	user, err := store.Login(nil, Username, Password)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, err := user.GetMailbox("INBOX")
	if err != nil {
		t.Fatal(err)
	}
	s := &IMAPServer{valid: 1, inbox: mailbox.(*memory.Mailbox)}
	s.inbox.Messages = nil
	imapServer := server.New(&imapBackend{Backend: store, server: s})
	config := &tls.Config{Certificates: []tls.Certificate{certificate}}
	imapServer.TLSConfig = config
	imapServer.Debug = s
	imapServer.ErrorLog = discard{}
	listener, err := net.Listen("tcp", Host+":0")
	if err != nil {
		t.Fatal(err)
	}
	s.Port = listener.Addr().(*net.TCPAddr).Port
	if implicitTLS {
		listener = tls.NewListener(listener, config)
	}
	go func() { _ = imapServer.Serve(listener) }()
	t.Cleanup(func() { _ = imapServer.Close() })
	return s
}

// Add puts a raw message into the INBOX.
func (s *IMAPServer) Add(uid uint32, raw string, flags ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body := []byte(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", "\r\n"))
	s.inbox.Messages = append(s.inbox.Messages, &memory.Message{Uid: uid, Date: time.Now(), Size: uint32(len(body)), Flags: flags, Body: body})
}

// Renumber simulates a server that assigns new UIDs (UIDVALIDITY change).
func (s *IMAPServer) Renumber(validity uint32, offset uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.valid = validity
	for _, m := range s.inbox.Messages {
		m.Uid += offset
	}
}

// Flags returns the flags of all messages as stored on the server.
func (s *IMAPServer) Flags() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := [][]string{}
	for _, m := range s.inbox.Messages {
		result = append(result, append([]string{}, m.Flags...))
	}
	return result
}

// Traffic returns the decrypted protocol exchange.
func (s *IMAPServer) Traffic() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.traffic.String()
}

func (s *IMAPServer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.traffic.Write(p)
}

type discard struct{}

func (discard) Printf(string, ...any) {}
func (discard) Println(...any)        {}

type imapBackend struct {
	backend.Backend
	server *IMAPServer
}

func (b *imapBackend) Login(info *imap.ConnInfo, username, password string) (backend.User, error) {
	user, err := b.Backend.Login(info, username, password)
	if err != nil {
		return nil, err
	}
	return &imapUser{User: user, server: b.server}, nil
}

type imapUser struct {
	backend.User
	server *IMAPServer
}

func (u *imapUser) GetMailbox(name string) (backend.Mailbox, error) {
	mailbox, err := u.User.GetMailbox(name)
	if err != nil {
		return nil, err
	}
	return &imapMailbox{Mailbox: mailbox, server: u.server}, nil
}

type imapMailbox struct {
	backend.Mailbox
	server *IMAPServer
}

func (m *imapMailbox) Status(items []imap.StatusItem) (*imap.MailboxStatus, error) {
	m.server.mu.Lock()
	defer m.server.mu.Unlock()
	status, err := m.Mailbox.Status(items)
	if err == nil {
		status.UidValidity = m.server.valid
	}
	return status, err
}
