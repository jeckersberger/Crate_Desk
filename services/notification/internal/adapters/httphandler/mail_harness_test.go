package httphandler_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/netguard"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/imapinbox"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/projectclient"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/mailtest"
)

type person struct {
	id, tenant  uuid.UUID
	email, role string
}

type fakeMailer struct{ sent []application.SendRequest }

func (f *fakeMailer) Send(_ context.Context, _ uuid.UUID, req application.SendRequest) maildelivery.Outcome {
	f.sent = append(f.sent, req)
	return maildelivery.Outcome{Status: "accepted", Code: "accepted_by_smtp"}
}

// mailSystem is the complete module: real database, router, IMAP and SMTP
// client against servers inside this process.
type mailSystem struct {
	t       *testing.T
	pool    *pgxpool.Pool
	router  http.Handler
	sync    *application.MailSyncService
	imap    *mailtest.IMAPServer
	smtp    *mailtest.SMTPServer
	mailer  *fakeMailer
	project uuid.UUID
	admin   person
	anna    person
	ben     person
	foreign person
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "mail_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, dropErr := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); dropErr != nil {
			t.Error(dropErr)
		}
		admin.Close()
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

var migrationsDir = filepath.Join("..", "..", "..", "migrations")

func newMailSystem(t *testing.T) *mailSystem {
	t.Helper()
	pool := testPool(t)
	if err := database.RunMigrations(context.Background(), pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	certificate, roots := mailtest.Certificate(t)
	tenant := uuid.New()
	s := &mailSystem{t: t, pool: pool, imap: mailtest.StartIMAP(t, certificate, true), smtp: mailtest.StartSMTP(t, certificate), mailer: &fakeMailer{}, project: uuid.New(),
		admin:   person{uuid.New(), tenant, "admin@example.test", "admin"},
		anna:    person{uuid.New(), tenant, "anna@example.test", "user"},
		ben:     person{uuid.New(), tenant, "ben@example.test", "user"},
		foreign: person{uuid.New(), uuid.New(), "admin@andere.test", "admin"}}
	projects := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/projects/"+s.project.String() || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `{"data":{"id":%q,"tenant_id":%q,"name":"Sommerfest"},"error":null}`, s.project, tenant)
	}))
	t.Cleanup(projects.Close)

	log := zerolog.Nop()
	codec, err := maildelivery.NewCodec(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	guard, err := netguard.New(mailtest.Host, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	secrets, inbox := application.NewMailboxSecrets(codec), &imapinbox.Client{Dial: guard.DialContext, RootCAs: roots}
	transport := &maildelivery.Transport{Timeout: 10 * time.Second, RootCAs: roots, Dial: guard.DialContext}
	mailboxes, messages, lookup := postgres.NewMailboxRepo(pool), postgres.NewMailMessageRepo(pool), projectclient.New(projects.URL)
	notifications := application.NewNotificationService(postgres.NewNotificationRepo(pool), log)
	preferences := application.NewPreferenceService(postgres.NewPreferenceRepo(pool), log)
	s.sync = application.NewMailSyncService(postgres.NewMailSyncRepo(pool), mailboxes, secrets, inbox,
		application.NewMailNotifier(notifications, preferences, s.mailer, log), time.Minute, log)
	mail := httphandler.NewMailHandler(application.NewMailboxService(mailboxes, secrets, inbox, transport), application.NewMailService(messages, lookup),
		application.NewMailOutboundService(postgres.NewMailOutboundRepo(pool), messages, mailboxes, secrets, transport, lookup, log), s.sync, log)
	hub := httphandler.NewWSHub(log)
	go hub.Run()
	notifications.OnCreated(hub.BroadcastToUser)
	same := func(next http.Handler) http.Handler { return next }
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	s.router = httphandler.NewRouter(httphandler.NewNotificationHandler(notifications, log), httphandler.NewPreferenceHandler(preferences, log),
		httphandler.NewEmailHandler(application.NewEmailService(application.EmailConfig{}, log), log), httphandler.NewWSHandler(hub, log, []string{"*"}),
		ok, ok, testutil.TestJWTMiddleware(), same, same, same, mail.Routes)
	return s
}

// call performs a request and decodes the data field of the answer.
func (s *mailSystem) call(as person, method, path string, body any, wantStatus int) map[string]any {
	s.t.Helper()
	recorder := s.raw(as, method, path, body)
	if recorder.Code != wantStatus {
		s.t.Fatalf("%s %s: want %d, got %d: %s", method, path, wantStatus, recorder.Code, recorder.Body)
	}
	var envelope map[string]any
	if recorder.Body.Len() > 0 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			s.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return envelope
}

func (s *mailSystem) raw(as person, method, path string, body any) *httptest.ResponseRecorder {
	req := testutil.NewJSONRequest(method, path, body)
	recorder := httptest.NewRecorder()
	s.router.ServeHTTP(recorder, testutil.WithAuth(req, as.id, as.tenant, as.email, as.role))
	return recorder
}

func (s *mailSystem) item(as person, method, path string, body any) map[string]any {
	s.t.Helper()
	data, ok := s.call(as, method, path, body, http.StatusOK)["data"].(map[string]any)
	if !ok {
		s.t.Fatalf("%s %s: no object", method, path)
	}
	return data
}

func (s *mailSystem) items(as person, path string) []map[string]any {
	s.t.Helper()
	result := []map[string]any{}
	for _, entry := range s.call(as, http.MethodGet, path, nil, http.StatusOK)["data"].([]any) {
		result = append(result, entry.(map[string]any))
	}
	return result
}

func (s *mailSystem) settings(kind, email string) map[string]any {
	return map[string]any{"type": kind, "label": "Postfach " + email, "email": email, "sender_name": "Müller Technik", "username": mailtest.Username, "password": mailtest.Password,
		"imap_host": mailtest.Host, "imap_port": s.imap.Port, "imap_tls_mode": "implicit", "smtp_host": mailtest.Host, "smtp_port": s.smtp.Port, "smtp_tls_mode": "implicit"}
}

func (s *mailSystem) mailbox(as person, kind, email string) string {
	s.t.Helper()
	return s.call(as, http.MethodPost, "/api/v1/mail/mailboxes", s.settings(kind, email), http.StatusCreated)["data"].(map[string]any)["id"].(string)
}

func (s *mailSystem) fetch(as person, mailbox string) float64 {
	s.t.Helper()
	return s.item(as, http.MethodPost, "/api/v1/mail/mailboxes/"+mailbox+"/sync", nil)["new_messages"].(float64)
}

func (s *mailSystem) count(query string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func rawMail(subject, id string) string {
	return "From: Kunde <kunde@example.test>\nTo: info@example.test\nSubject: " + subject + "\nMessage-ID: <" + id + "@example.test>\n\nHallo " + subject + "\n"
}
