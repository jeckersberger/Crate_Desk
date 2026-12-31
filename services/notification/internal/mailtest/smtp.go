package mailtest

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
)

// SMTPServer accepts messages over implicit TLS and keeps them in memory.
type SMTPServer struct {
	Port int
	// RejectRecipient answers RCPT for this address with 550.
	RejectRecipient string
	// DropAfterData closes the connection instead of confirming the message.
	DropAfterData bool

	mu       sync.Mutex
	messages []SMTPMessage
	logins   int
}

type SMTPMessage struct {
	From       string
	Recipients []string
	Data       string
}

func StartSMTP(t testing.TB, certificate tls.Certificate) *SMTPServer {
	t.Helper()
	listener, err := tls.Listen("tcp", Host+":0", &tls.Config{Certificates: []tls.Certificate{certificate}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	s := &SMTPServer{Port: listener.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *SMTPServer) Messages() []SMTPMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SMTPMessage{}, s.messages...)
}

// Logins counts successful sign-ins.
func (s *SMTPServer) Logins() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logins
}

// Configure changes the behaviour while the server is running.
func (s *SMTPServer) Configure(change func(s *SMTPServer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s)
}

func (s *SMTPServer) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	reply := func(line string) { fmt.Fprintf(conn, "%s\r\n", line) }
	reply("220 test ESMTP")
	message := SMTPMessage{}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		command := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(command, "EHLO"):
			reply("250-test")
			reply("250 AUTH PLAIN")
		case strings.HasPrefix(command, "AUTH PLAIN "):
			decoded, _ := base64.StdEncoding.DecodeString(line[len("AUTH PLAIN "):])
			if string(decoded) != "\x00"+Username+"\x00"+Password {
				reply("535 denied")
				continue
			}
			s.Configure(func(s *SMTPServer) { s.logins++ })
			reply("235 ok")
		case strings.HasPrefix(command, "MAIL FROM:"):
			message = SMTPMessage{From: address(line)}
			reply("250 ok")
		case strings.HasPrefix(command, "RCPT TO:"):
			if s.rejects(address(line)) {
				reply("550 unknown user")
				continue
			}
			message.Recipients = append(message.Recipients, address(line))
			reply("250 ok")
		case command == "DATA":
			reply("354 go ahead")
			if message.Data, err = readData(reader); err != nil || s.store(message) {
				return
			}
			reply("250 queued")
		case command == "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}

func (s *SMTPServer) rejects(recipient string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return recipient == s.RejectRecipient
}

func (s *SMTPServer) store(message SMTPMessage) (drop bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, message)
	return s.DropAfterData
}

func readData(reader *bufio.Reader) (string, error) {
	var data strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}
		if line == ".\r\n" {
			return data.String(), nil
		}
		data.WriteString(strings.TrimPrefix(line, "."))
	}
}

func address(line string) string {
	_, rest, _ := strings.Cut(line, "<")
	value, _, _ := strings.Cut(rest, ">")
	return value
}
