package imapinbox

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/netguard"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/mailtest"
)

const plainMail = "From: Anna Beispiel <anna@example.test>\nTo: info@example.test\nCc: kopie@example.test\nReply-To: antwort@example.test\n" +
	"Subject: =?utf-8?q?Anfrage_f=C3=BCr_M=C3=A4rz?=\nMessage-ID: <eins@example.test>\nReferences: <null@example.test>\n" +
	"Content-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\n\nGr=FC=DFe aus K=F6ln\n"

const multipartMail = "From: anna@example.test\nTo: info@example.test\nSubject: Angebot\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=x\n\n" +
	"--x\nContent-Type: multipart/alternative; boundary=y\n\n--y\nContent-Type: text/plain\n\nText\n--y\nContent-Type: text/html\n\n<p onclick=\"x()\">Hallo</p>\n--y--\n" +
	"--x\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=\"../../plan.pdf\"\nContent-Transfer-Encoding: base64\n\nUERG\n--x--\n"

func setup(t *testing.T, implicit bool, allowed string) (*mailtest.IMAPServer, *Client, domain.MailboxSettings) {
	t.Helper()
	certificate, roots := mailtest.Certificate(t)
	server := mailtest.StartIMAP(t, certificate, implicit)
	mode := domain.TLSStart
	if implicit {
		mode = domain.TLSImplicit
	}
	return server, testClient(t, allowed, roots), domain.MailboxSettings{IMAPHost: mailtest.Host, IMAPPort: server.Port, IMAPTLSMode: mode, Username: mailtest.Username}
}

func testClient(t *testing.T, allowed string, roots *x509.CertPool) *Client {
	t.Helper()
	guard, err := netguard.New(allowed, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return &Client{Dial: guard.DialContext, RootCAs: roots}
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestReadsWithoutChangingTheServer(t *testing.T) {
	for _, implicit := range []bool{true, false} {
		t.Run(fmt.Sprintf("implicit=%v", implicit), func(t *testing.T) {
			server, client, settings := setup(t, implicit, mailtest.Host)
			server.Add(3, plainMail)
			server.Add(7, multipartMail, `\Seen`)
			session, err := client.Open(testContext(t), settings, mailtest.Password)
			if err != nil {
				t.Fatal(err)
			}
			uids, err := session.NewUIDs(0, 200)
			if err != nil || fmt.Sprint(uids) != "[3 7]" {
				t.Fatalf("uids %v, %v", uids, err)
			}
			messages, err := session.Fetch(uids)
			if err != nil || len(messages) != 2 {
				t.Fatalf("messages %d, %v", len(messages), err)
			}
			newer, err := session.NewUIDs(7, 200)
			if err != nil || len(newer) != 0 {
				t.Fatalf("known messages listed again: %v, %v", newer, err)
			}
			session.Close()

			first, second := messages[0], messages[1]
			if first.Subject != "Anfrage für März" || !strings.Contains(first.BodyText, "Grüße aus Köln") || first.FromName != "Anna Beispiel" ||
				first.ReplyTo != "antwort@example.test" || first.MessageID != "eins@example.test" || first.References[0] != "null@example.test" || first.Cc[0] != "kopie@example.test" || first.IsRead {
				t.Fatalf("first message: %+v", first)
			}
			if !second.IsRead || !strings.Contains(second.BodyHTML, "Hallo") || strings.TrimSpace(second.BodyText) != "Text" || len(second.Attachments) != 1 ||
				second.Attachments[0].Filename != "plan.pdf" || string(second.Attachments[0].Data) != "PDF" {
				t.Fatalf("second message: %+v", second)
			}
			if flags := fmt.Sprint(server.Flags()); flags != `[[] [\Seen]]` {
				t.Fatalf("flags changed: %s", flags)
			}
			traffic := strings.ToUpper(server.Traffic())
			for _, command := range []string{" SELECT ", " STORE ", " EXPUNGE", " APPEND "} {
				if strings.Contains(traffic, command) {
					t.Errorf("client used %q", command)
				}
			}
			if !strings.Contains(traffic, " EXAMINE ") || strings.Contains(traffic, " BODY[") && !strings.Contains(traffic, "BODY.PEEK[") {
				t.Error("inbox was not read with EXAMINE and PEEK")
			}
		})
	}
}

func TestInitialImportIsLimitedToNewest(t *testing.T) {
	server, client, settings := setup(t, true, mailtest.Host)
	for uid := uint32(1); uid <= 10; uid++ {
		server.Add(uid, plainMail)
	}
	session, err := client.Open(testContext(t), settings, mailtest.Password)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	uids, err := session.NewUIDs(0, 3)
	if err != nil || fmt.Sprint(uids) != "[8 9 10]" {
		t.Fatalf("uids %v, %v", uids, err)
	}
}

func TestOversizedMessageKeepsOnlyHeaders(t *testing.T) {
	server, client, settings := setup(t, true, mailtest.Host)
	server.Add(1, plainMail+strings.Repeat(strings.Repeat("x", 998)+"\n", 21*1100))
	session, err := client.Open(testContext(t), settings, mailtest.Password)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	messages, err := session.Fetch([]uint32{1})
	if err != nil || len(messages) != 1 {
		t.Fatalf("%d messages, %v", len(messages), err)
	}
	if m := messages[0]; !m.IsTruncated || m.Subject != "Anfrage für März" || len(m.BodyText) > 10 {
		t.Fatalf("truncated=%v subject=%q body=%d", m.IsTruncated, m.Subject, len(m.BodyText))
	}
}

func TestOpenReportsStableCodes(t *testing.T) {
	_, client, settings := setup(t, true, mailtest.Host)
	_, blocked, _ := setup(t, true, "")
	untrusted := testClient(t, mailtest.Host, x509.NewCertPool())
	closed := settings
	closed.IMAPPort = 1
	for _, test := range []struct {
		name, code, password string
		client               *Client
		settings             domain.MailboxSettings
	}{
		{"wrong password", "authentication_failed", "falsch", client, settings},
		{"internal address", "address_blocked", mailtest.Password, blocked, settings},
		{"unknown certificate", "tls_failed", mailtest.Password, untrusted, settings},
		{"closed port", "connect_failed", mailtest.Password, client, closed},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := test.client.Open(testContext(t), test.settings, test.password)
			var inboxErr *domain.InboxError
			if !errors.As(err, &inboxErr) || inboxErr.Code != test.code {
				t.Fatalf("want %s, got %v", test.code, err)
			}
			if domain.MailCodeText(test.code) == domain.MailCodeText("internal_error") {
				t.Errorf("no German text for %s", test.code)
			}
		})
	}
}

func TestBrokenMessagesNeverFail(t *testing.T) {
	for _, raw := range []string{"", "\x00\xff\xfe", "Content-Type: multipart/mixed; boundary=\n\n--", "Subject: =?utf-8?q?=FF=00?=\nFrom: <<>>\n\nx\x00y",
		"Content-Type: multipart/mixed; boundary=a\n\n--a\nContent-Type: text/plain; charset=unbekannt\n\nabc\n--a"} {
		m := parseMessage([]byte(raw), time.Time{})
		if m == nil || m.ReceivedAt == nil || len(m.ContentHash) == 0 {
			t.Fatalf("message lost: %q", raw)
		}
		if strings.ContainsRune(m.Subject+m.BodyText, 0) {
			t.Errorf("NUL kept in %q", raw)
		}
	}
}
