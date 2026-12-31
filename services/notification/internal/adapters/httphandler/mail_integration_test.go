package httphandler_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/mailtest"
)

func TestMailMigrationKeepsExistingData(t *testing.T) {
	pool, ctx, old := testPool(t), context.Background(), t.TempDir()
	for _, name := range []string{"001_initial.sql", "002_outbox.sql"} {
		content, err := os.ReadFile(filepath.Join(migrationsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(old, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(ctx, pool, old); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO notification_preferences (tenant_id, user_id, channel, type) VALUES ($1, $2, 'email', 'info')`, uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
			t.Fatal(err)
		}
	}
	var kept int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM notification_preferences WHERE recipient_email = ''`).Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("kept %d, %v", kept, err)
	}
}

func TestMailboxLifecycle(t *testing.T) {
	s := newMailSystem(t)
	id := s.mailbox(s.admin, "general", "info@example.test")
	path := "/api/v1/mail/mailboxes/" + id

	if body := s.raw(s.admin, http.MethodGet, "/api/v1/mail/mailboxes", nil).Body.String(); strings.Contains(body, mailtest.Password) || strings.Contains(body, "sealed") {
		t.Fatalf("password returned: %s", body)
	}
	if s.count(`SELECT COUNT(*) FROM mail_mailboxes WHERE position($1::bytea IN sealed_password) > 0`, []byte(mailtest.Password)) != 0 {
		t.Fatal("password stored in clear text")
	}
	result := s.item(s.admin, http.MethodPost, path+"/test", nil)
	if result["imap"].(map[string]any)["ok"] != true || result["smtp"].(map[string]any)["ok"] != true || s.smtp.Logins() != 1 || len(s.smtp.Messages()) != 0 {
		t.Fatalf("connection test: %v", result)
	}
	s.call(s.admin, http.MethodPost, "/api/v1/mail/mailboxes", s.settings("invoices", "INFO@example.test"), http.StatusConflict)

	// The stored password survives a rename but must not follow to another server.
	change := s.settings("invoices", "info@example.test")
	change["label"], change["password"] = "Rechnungen", ""
	if updated := s.item(s.admin, http.MethodPut, path, change); updated["label"] != "Rechnungen" || updated["type"] != "invoices" {
		t.Fatalf("update: %v", updated)
	}
	change["smtp_host"] = "mail.example.test"
	s.call(s.admin, http.MethodPut, path, change, http.StatusBadRequest)
	change = s.settings("invoices", "info@example.test")
	change["password"] = "falsch"
	s.item(s.admin, http.MethodPut, path, change)
	result = s.item(s.admin, http.MethodPost, path+"/test", nil)
	if result["imap"].(map[string]any)["code"] != "authentication_failed" || result["smtp"].(map[string]any)["code"] != "authentication_failed" {
		t.Fatalf("wrong password not reported: %v", result)
	}

	// Shared mailboxes: users may read and send, but neither see nor change the connection.
	visible := s.items(s.anna, "/api/v1/mail/mailboxes")
	if len(visible) != 1 || visible[0]["can_manage"] != false || visible[0]["imap_host"] != nil || visible[0]["username"] != nil {
		t.Fatalf("user view: %v", visible)
	}
	s.call(s.anna, http.MethodPut, path, s.settings("general", "info@example.test"), http.StatusForbidden)
	s.call(s.anna, http.MethodDelete, path, nil, http.StatusForbidden)
	s.call(s.anna, http.MethodPost, "/api/v1/mail/mailboxes", s.settings("general", "neu@example.test"), http.StatusForbidden)
	s.call(person{uuid.New(), s.admin.tenant, "v@example.test", "viewer"}, http.MethodGet, "/api/v1/mail", nil, http.StatusForbidden)

	s.call(s.admin, http.MethodDelete, path, nil, http.StatusNoContent)
	if len(s.items(s.admin, "/api/v1/mail/mailboxes")) != 0 || s.count(`SELECT COUNT(*) FROM mail_mailboxes WHERE sealed_password IS NOT NULL`) != 0 {
		t.Fatal("mailbox or password still present")
	}
	if again := s.mailbox(s.admin, "general", "info@example.test"); again != id {
		t.Fatal("removed shared mailbox was not continued")
	}
}

func TestImportOrganiseAndSeparate(t *testing.T) {
	s := newMailSystem(t)
	s.imap.Add(4, rawMail("Erste", "a"))
	s.imap.Add(9, rawMail("Zweite", "b"), `\Seen`)
	shared, private := s.mailbox(s.admin, "general", "info@example.test"), s.mailbox(s.anna, "personal", "anna@example.test")
	if got := s.fetch(s.admin, shared); got != 2 {
		t.Fatalf("imported %v", got)
	}
	if got := s.fetch(s.admin, shared); got != 0 {
		t.Fatalf("imported twice: %v", got)
	}
	s.fetch(s.anna, private)

	// Personal mail is invisible to everybody else, even to administrators.
	if len(s.items(s.anna, "/api/v1/mail")) != 4 || len(s.items(s.admin, "/api/v1/mail")) != 2 || len(s.items(s.ben, "/api/v1/mail")) != 2 {
		t.Fatal("wrong visibility")
	}
	secret := s.items(s.anna, "/api/v1/mail?mailbox_type=personal&q=Erste")[0]["id"].(string)
	open := s.items(s.admin, "/api/v1/mail?is_read=false")[0]["id"].(string)
	for _, access := range []struct {
		as person
		id string
	}{{s.admin, secret}, {s.ben, secret}, {s.foreign, open}} {
		message := "/api/v1/mail/messages/" + access.id
		s.call(access.as, http.MethodGet, message, nil, http.StatusNotFound)
		s.call(access.as, http.MethodPut, message+"/read", map[string]any{"is_read": true}, http.StatusNotFound)
		s.call(access.as, http.MethodPut, message+"/archived", map[string]any{"archived": true}, http.StatusNotFound)
		s.call(access.as, http.MethodPut, message+"/project", map[string]any{"project_id": nil}, http.StatusNotFound)
	}
	s.call(s.admin, http.MethodPost, "/api/v1/mail/mailboxes/"+private+"/sync", nil, http.StatusNotFound)
	s.call(s.admin, http.MethodDelete, "/api/v1/mail/mailboxes/"+private, nil, http.StatusNotFound)
	s.call(s.foreign, http.MethodDelete, "/api/v1/mail/mailboxes/"+shared, nil, http.StatusNotFound)
	if len(s.items(s.foreign, "/api/v1/mail")) != 0 || len(s.items(s.foreign, "/api/v1/mail/mailboxes")) != 0 {
		t.Fatal("foreign tenant sees mail")
	}

	// Read state, project and archive persist here and never reach the server.
	message := "/api/v1/mail/messages/" + open
	if counts := s.item(s.admin, http.MethodGet, "/api/v1/mail/unread-count", nil); counts["total"] != 1.0 || counts["general"] != 1.0 {
		t.Fatalf("unread: %v", counts)
	}
	s.item(s.admin, http.MethodPut, message+"/read", map[string]any{"is_read": true})
	s.call(s.admin, http.MethodPut, message+"/project", map[string]any{"project_id": uuid.New()}, http.StatusNotFound)
	s.item(s.admin, http.MethodPut, message+"/project", map[string]any{"project_id": s.project})
	s.item(s.admin, http.MethodPut, message+"/archived", map[string]any{"archived": true})
	stored := s.item(s.ben, http.MethodGet, message, nil)
	if stored["is_read"] != true || stored["is_archived"] != true || stored["project_name"] != "Sommerfest" || !strings.Contains(stored["body_text"].(string), "Hallo Erste") {
		t.Fatalf("not persisted: %v", stored)
	}
	if len(s.items(s.admin, "/api/v1/mail")) != 1 || len(s.items(s.admin, "/api/v1/mail?archived=true&project_id="+s.project.String())) != 1 {
		t.Fatal("archive filter")
	}
	if strings.Contains(strings.ToUpper(s.imap.Traffic()), " STORE ") {
		t.Fatal("status changed on the mail server")
	}

	// A new UIDVALIDITY renumbers known messages; only the really new one is added.
	s.imap.Renumber(2, 100)
	s.imap.Add(300, rawMail("Dritte", "c"))
	if got := s.fetch(s.admin, shared); got != 1 {
		t.Fatalf("after renumbering: %v", got)
	}
	if s.item(s.admin, http.MethodGet, message, nil)["project_name"] != "Sommerfest" {
		t.Fatal("assignment lost")
	}

	// Shared correspondence survives the mailbox, personal mail goes with it.
	s.call(s.admin, http.MethodDelete, "/api/v1/mail/mailboxes/"+shared, nil, http.StatusNoContent)
	s.call(s.anna, http.MethodDelete, "/api/v1/mail/mailboxes/"+private, nil, http.StatusNoContent)
	if len(s.items(s.anna, "/api/v1/mail")) != 2 || s.count(`SELECT COUNT(*) FROM mail_messages`) != 3 {
		t.Fatal("wrong messages after removal")
	}
}

func TestDraftsAndSending(t *testing.T) {
	s := newMailSystem(t)
	s.imap.Add(1, rawMail("Anfrage", "frage"))
	mailbox := s.mailbox(s.admin, "general", "info@example.test")
	s.fetch(s.admin, mailbox)
	question := s.items(s.anna, "/api/v1/mail")[0]["id"]

	id := uuid.NewString()
	draft := map[string]any{"id": id, "mailbox_id": nil, "to": []string{"kun"}, "subject": "", "body_text": "Entwurf", "reply_to_message_id": question,
		"attachments": []any{map[string]any{"filename": "Plan März.pdf", "mime_type": "application/pdf", "data": base64.StdEncoding.EncodeToString([]byte("PDF"))}}}
	saved := s.item(s.anna, http.MethodPut, "/api/v1/mail/drafts/"+id, draft)
	attachment := saved["attachments"].([]any)[0].(map[string]any)["id"].(string)
	if saved["status"] != "draft" || saved["revision"] != 1.0 || saved["to"].([]any)[0] != "kun" {
		t.Fatalf("draft: %v", saved)
	}
	if len(s.items(s.anna, "/api/v1/mail/drafts")) != 1 || len(s.items(s.admin, "/api/v1/mail/drafts")) != 0 {
		t.Fatal("drafts belong to their author")
	}
	s.call(s.admin, http.MethodGet, "/api/v1/mail/messages/"+id, nil, http.StatusNotFound)
	s.call(s.admin, http.MethodPut, "/api/v1/mail/drafts/"+id, map[string]any{"id": id, "body_text": "fremd"}, http.StatusConflict)
	file := s.raw(s.anna, http.MethodGet, "/api/v1/mail/messages/"+id+"/attachments/"+attachment, nil)
	if file.Body.String() != "PDF" || !strings.HasPrefix(file.Header().Get("Content-Disposition"), "attachment") || file.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("attachment: %v %s", file.Header(), file.Body)
	}
	final := map[string]any{"id": id, "expected_revision": 7, "mailbox_id": mailbox, "to": []string{"kunde@example.test"}, "cc": []string{"chef@example.test"},
		"subject": "Grüße", "body_text": "Hallo\nWelt", "project_id": s.project, "attachment_ids": []string{attachment}}
	s.call(s.anna, http.MethodPut, "/api/v1/mail/drafts/"+id, final, http.StatusConflict)
	final["expected_revision"] = 1

	sent := s.item(s.anna, http.MethodPost, "/api/v1/mail/send", final)
	if sent["status"] != "accepted" || sent["status_code"] != "accepted_by_smtp" || sent["sent_at"] == nil || sent["project_name"] != "Sommerfest" {
		t.Fatalf("sent: %v", sent)
	}
	if again := s.item(s.anna, http.MethodPost, "/api/v1/mail/send", final); again["status"] != "accepted" {
		t.Fatalf("repeated: %v", again)
	}
	messages := s.smtp.Messages()
	if len(messages) != 1 {
		t.Fatalf("message transmitted %d times", len(messages))
	}
	data := messages[0].Data
	if strings.Join(messages[0].Recipients, ",") != "kunde@example.test,chef@example.test" || messages[0].From != "info@example.test" || !strings.Contains(data, "In-Reply-To: <frage@example.test>") ||
		!strings.Contains(data, "Message-ID: <"+id+"@example.test>") || !strings.Contains(data, base64.StdEncoding.EncodeToString([]byte("PDF"))) {
		t.Fatalf("transmitted: %+v", messages[0])
	}
	s.call(s.anna, http.MethodPut, "/api/v1/mail/drafts/"+id, map[string]any{"id": id, "body_text": "zu spät"}, http.StatusConflict)
	s.call(s.anna, http.MethodDelete, "/api/v1/mail/drafts/"+id, nil, http.StatusNotFound)
	if len(s.items(s.admin, "/api/v1/mail?direction=outbound")) != 1 || len(s.items(s.anna, "/api/v1/mail/drafts")) != 0 {
		t.Fatal("sent list")
	}

	// Forwarding copies a stored attachment, but only one the author may read.
	forward := map[string]any{"id": uuid.NewString(), "mailbox_id": mailbox, "to": []string{"dritte@example.test"}, "subject": "WG", "body_text": "Siehe Anhang", "attachment_ids": []string{attachment}}
	if copied := s.item(s.ben, http.MethodPost, "/api/v1/mail/send", forward); len(copied["attachments"].([]any)) != 1 {
		t.Fatalf("forward: %v", copied)
	}
	forward["id"] = uuid.NewString()
	s.call(s.foreign, http.MethodPost, "/api/v1/mail/send", forward, http.StatusNotFound)
	forward["mailbox_id"] = nil
	s.call(s.foreign, http.MethodPut, "/api/v1/mail/drafts/"+forward["id"].(string), forward, http.StatusNotFound)
}

func TestSendingReportsFailuresHonestly(t *testing.T) {
	s := newMailSystem(t)
	mailbox := s.mailbox(s.admin, "general", "info@example.test")
	id := uuid.NewString()
	mail := map[string]any{"id": id, "mailbox_id": mailbox, "to": []string{"weg@example.test"}, "subject": "Test", "body_text": "Text"}
	for field, bad := range map[string]any{"to": []string{}, "subject": "", "body_text": " ", "mailbox_id": nil} {
		broken := map[string]any{"id": id, "mailbox_id": mailbox, "to": []string{"a@example.test"}, "subject": "Test", "body_text": "Text", field: bad}
		s.call(s.admin, http.MethodPost, "/api/v1/mail/send", broken, http.StatusBadRequest)
	}
	s.smtp.Configure(func(m *mailtest.SMTPServer) { m.RejectRecipient = "weg@example.test" })
	failed := s.item(s.admin, http.MethodPost, "/api/v1/mail/send", mail)
	if failed["status"] != "failed" || failed["status_code"] != "recipient_rejected" || failed["sent_at"] != nil || len(s.smtp.Messages()) != 0 {
		t.Fatalf("failure: %v", failed)
	}
	mail["to"] = []string{"da@example.test"}
	if retried := s.item(s.admin, http.MethodPost, "/api/v1/mail/send", mail); retried["status"] != "accepted" {
		t.Fatalf("retry: %v", retried)
	}
	s.smtp.Configure(func(m *mailtest.SMTPServer) { m.DropAfterData = true })
	mail["id"] = uuid.NewString()
	for range 2 { // The second request must not send again: the server may have accepted the message.
		if unknown := s.item(s.admin, http.MethodPost, "/api/v1/mail/send", mail); unknown["status"] != "unknown" || !strings.Contains(unknown["status_text"].(string), "unbekannt") {
			t.Fatalf("unknown: %v", unknown)
		}
	}
	if n := len(s.smtp.Messages()); n != 2 {
		t.Fatalf("transmitted %d", n)
	}
}

func TestNotificationsFollowPreferences(t *testing.T) {
	s := newMailSystem(t)
	unread := func(as person) float64 {
		return s.item(as, http.MethodGet, "/api/v1/notifications/unread-count", nil)["count"].(float64)
	}
	set := func(as person, prefType, channel string, enabled bool) {
		s.item(as, http.MethodPut, "/api/v1/notification-preferences", map[string]any{"type": prefType, "channel": channel, "enabled": enabled})
	}
	shared, private := s.mailbox(s.admin, "general", "info@example.test"), s.mailbox(s.anna, "personal", "anna@example.test")
	s.fetch(s.admin, shared)
	s.fetch(s.anna, private)
	set(s.ben, domain.PrefMailShared, domain.ChannelInApp, true)
	s.imap.Add(1, rawMail("Neu", "n1"))
	s.imap.Add(2, rawMail("Neu 2", "n2"))
	s.fetch(s.admin, shared)
	s.fetch(s.anna, private)
	if unread(s.ben) != 1 || unread(s.anna) != 1 || unread(s.admin) != 0 {
		t.Fatalf("ben %v anna %v admin %v", unread(s.ben), unread(s.anna), unread(s.admin))
	}
	own := s.items(s.anna, "/api/v1/notifications")[0]["id"].(string)
	s.call(s.ben, http.MethodPatch, "/api/v1/notifications/"+own+"/read", nil, http.StatusNotFound)

	// A disturbed import is reported once, after the third failure.
	set(s.admin, domain.PrefMailSyncFailed, domain.ChannelEmail, true)
	broken := s.settings("general", "info@example.test")
	broken["password"] = "falsch"
	s.item(s.admin, http.MethodPut, "/api/v1/mail/mailboxes/"+shared, broken)
	for range 5 {
		s.call(s.admin, http.MethodPost, "/api/v1/mail/mailboxes/"+shared+"/sync", nil, http.StatusBadGateway)
	}
	if unread(s.admin) != 1 || len(s.mailer.sent) != 1 || s.mailer.sent[0].To != s.admin.email {
		t.Fatalf("admin %v, mails %+v", unread(s.admin), s.mailer.sent)
	}
	if state := s.items(s.admin, "/api/v1/mail/mailboxes")[0]; state["sync_error"] != "authentication_failed" {
		t.Fatalf("state: %v", state)
	}
	if s.count(`SELECT COUNT(*) FROM mail_mailboxes WHERE next_sync_at > NOW() + INTERVAL '10 minutes'`) != 1 {
		t.Fatal("no backoff after repeated failures")
	}
}

func TestBackgroundImport(t *testing.T) {
	s := newMailSystem(t)
	s.imap.Add(1, rawMail("Automatisch", "x"))
	mailbox := s.mailbox(s.admin, "general", "info@example.test")
	stuck := uuid.New()
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO mail_messages (id, tenant_id, mailbox_id, author_user_id, direction, status, updated_at)
		VALUES ($1, $2, $3, $4, 'outbound', 'sending', NOW() - INTERVAL '1 hour')`, stuck, s.admin.tenant, mailbox, s.admin.id); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.sync.Run(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for s.count(`SELECT COUNT(*) FROM mail_mailboxes WHERE last_sync_at IS NOT NULL AND sync_lease_until IS NULL`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("mailbox was not imported")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	<-done
	if len(s.items(s.admin, "/api/v1/mail")) != 1 {
		t.Fatal("message missing")
	}
	if m := s.item(s.admin, http.MethodGet, "/api/v1/mail/messages/"+stuck.String(), nil); m["status"] != "unknown" || m["status_code"] != "interrupted" {
		t.Fatalf("interrupted send: %v", m)
	}
}
