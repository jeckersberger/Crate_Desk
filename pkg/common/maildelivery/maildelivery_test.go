package maildelivery

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCodecTenantPurposeAndTamper(t *testing.T) {
	c, e := NewCodec(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if e != nil {
		t.Fatal(e)
	}
	a, b := uuid.New(), uuid.New()
	sealed, e := c.Seal(a, "smtp-password:v1", []byte("sensitive"))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(sealed, []byte("sensitive")) {
		t.Fatal("plaintext leak")
	}
	for _, scope := range []struct {
		id      uuid.UUID
		purpose string
	}{{b, "smtp-password:v1"}, {a, "recovery:v1"}} {
		if _, e = c.Open(scope.id, scope.purpose, sealed); e == nil {
			t.Fatal("wrong scope decrypted")
		}
	}
	plain, e := c.Open(a, "smtp-password:v1", sealed)
	if e != nil || string(plain) != "sensitive" {
		t.Fatal(e)
	}
	sealed[len(sealed)-1] ^= 1
	if _, e = c.Open(a, "smtp-password:v1", sealed); e == nil {
		t.Fatal("tampering accepted")
	}
}
func testConfig() Config {
	return Config{Host: "localhost", Port: 587, TLSMode: "starttls", SenderEmail: "sender@example.test", BCCEmail: "copy@example.test"}
}
func TestMessageAttachmentsAndInjection(t *testing.T) {
	c := testConfig()
	m := Message{To: "to@example.test", Subject: "Prüfung", HTMLBody: "<p>Hello</p>", MessageID: "test@local.invalid", Attachments: []Attachment{{"invoice.pdf", "application/pdf", []byte("%PDF-test")}}}
	raw, to, e := BuildMessage(c, m)
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := mail.ReadMessage(bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = mail.ParseDate(parsed.Header.Get("Date")); e != nil {
		t.Fatal("missing valid Date header")
	}
	if len(to) != 2 || bytes.Contains(raw, []byte("Bcc:")) || !bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString([]byte("%PDF-test")))) {
		t.Fatalf("missing attachment or privacy leak")
	}
	for _, bad := range []string{"../secret.pdf", "x\r\nBcc: leak", "x\\file"} {
		m.Attachments[0].Filename = bad
		if _, _, e = BuildMessage(c, m); e == nil {
			t.Fatal("unsafe filename accepted")
		}
	}
	m.Attachments = nil
	m.Subject = "x\r\nBcc: leak"
	if _, _, e = BuildMessage(c, m); e == nil {
		t.Fatal("header injection accepted")
	}
	c.TLSMode = "none"
	if ValidateConfig(c) == nil {
		t.Fatal("plaintext SMTP accepted")
	}
}

func TestTransportTLSAndUnknownAcceptance(t *testing.T) {
	for _, mode := range []string{"implicit", "starttls"} {
		for _, drop := range []bool{false, true} {
			t.Run(mode+strconv.FormatBool(drop), func(t *testing.T) {
				certServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
				cert := certServer.TLS.Certificates[0]
				parsed := certServer.Certificate()
				certServer.Close()
				roots := x509.NewCertPool()
				roots.AddCert(parsed)
				listener, e := net.Listen("tcp", "127.0.0.1:0")
				if e != nil {
					t.Fatal(e)
				}
				defer listener.Close()
				done := make(chan string, 1)
				go func() {
					conn, e := listener.Accept()
					if e != nil {
						done <- ""
						return
					}
					defer conn.Close()
					_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
					tlsCfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
					if mode == "implicit" {
						conn = tls.Server(conn, tlsCfg)
					}
					reader := bufio.NewReader(conn)
					write := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
					write("220 capture ESMTP")
					for {
						line, e := reader.ReadString('\n')
						if e != nil {
							done <- ""
							return
						}
						switch {
						case strings.HasPrefix(line, "EHLO"):
							write("250-capture")
							write("250 STARTTLS")
						case strings.HasPrefix(line, "STARTTLS"):
							write("220 ready")
							conn = tls.Server(conn, tlsCfg)
							reader = bufio.NewReader(conn)
						case strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
							write("250 ok")
						case strings.HasPrefix(line, "DATA"):
							write("354 data")
							data, e := textproto.NewReader(reader).ReadDotBytes()
							if e != nil {
								done <- ""
								return
							}
							done <- string(data)
							if drop {
								return
							}
							write("250 queued")
						default:
							write("221 bye")
							return
						}
					}
				}()
				port := listener.Addr().(*net.TCPAddr).Port
				c := testConfig()
				c.Host = "127.0.0.1"
				c.Port = port
				c.TLSMode = mode
				out := (&Transport{Timeout: 3 * time.Second, RootCAs: roots}).Send(context.Background(), c, Message{To: "to@example.test", Subject: "Test", TextBody: "hello"})
				want := "accepted"
				if drop {
					want = "unknown"
				}
				if out.Status != want {
					t.Fatalf("%+v want %s", out, want)
				}
				if data := <-done; !strings.Contains(data, "Subject: Test") {
					t.Fatal("message absent")
				}
			})
		}
	}
}

func TestRemoteProviderScopeAndCredentials(t *testing.T) {
	tenant := uuid.New()
	credential := strings.Repeat("x", 32)
	wrong := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Service-Credential") != credential || r.Header.Get("X-Mail-Purpose") != "notification" {
			t.Error("missing service authentication")
		}
		id := tenant
		if wrong {
			id = uuid.New()
		}
		_, _ = io.WriteString(w, `{"data":{"tenant_id":"`+id.String()+`","purpose":"notification","revision":1,"config":{}}}`)
	}))
	defer server.Close()
	p, e := NewRemoteProvider(server.URL, credential)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = p.ConfigForTenant(context.Background(), tenant); e != nil {
		t.Fatal(e)
	}
	wrong = true
	if _, _, e = p.ConfigForTenant(context.Background(), tenant); e == nil {
		t.Fatal("foreign config accepted")
	}
}
