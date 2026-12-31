package main

import (
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/netguard"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/imapinbox"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/projectclient"
)

const (
	mailDialTimeout    = 15 * time.Second
	defaultSync        = 2 * time.Minute
	minimumSync        = 30 * time.Second
	defaultProjectHost = "http://cratedesk-project:8003"
)

// newMailModule wires the mailbox module and its background import.
func newMailModule(pool *pgxpool.Pool, events application.MailEvents, log zerolog.Logger) (*httphandler.MailHandler, *application.MailSyncService, error) {
	codec, err := maildelivery.NewCodec(os.Getenv("SMTP_ENCRYPTION_KEY"))
	if err != nil {
		return nil, nil, err
	}
	guard, err := netguard.New(os.Getenv("MAIL_ALLOWED_PRIVATE_NETWORKS"), mailDialTimeout)
	if err != nil {
		return nil, nil, fmt.Errorf("MAIL_ALLOWED_PRIVATE_NETWORKS: %w", err)
	}
	interval, err := syncInterval(os.Getenv("MAIL_SYNC_INTERVAL"))
	if err != nil {
		return nil, nil, err
	}
	projectURL := os.Getenv("PROJECT_BASE_URL")
	if projectURL == "" {
		projectURL = defaultProjectHost
	}
	secrets := application.NewMailboxSecrets(codec)
	projects := projectclient.New(projectURL)
	inbox := &imapinbox.Client{Dial: guard.DialContext}
	transport := &maildelivery.Transport{Timeout: 30 * time.Second, Dial: guard.DialContext}
	mailboxRepo, messageRepo := postgres.NewMailboxRepo(pool), postgres.NewMailMessageRepo(pool)

	sync := application.NewMailSyncService(postgres.NewMailSyncRepo(pool), mailboxRepo, secrets, inbox, events, interval, log)
	handler := httphandler.NewMailHandler(
		application.NewMailboxService(mailboxRepo, secrets, inbox, transport),
		application.NewMailService(messageRepo, projects),
		application.NewMailOutboundService(postgres.NewMailOutboundRepo(pool), messageRepo, mailboxRepo, secrets, transport, projects, log),
		sync, log)
	return handler, sync, nil
}

func syncInterval(value string) (time.Duration, error) {
	if value == "" {
		return defaultSync, nil
	}
	interval, err := time.ParseDuration(value)
	if err != nil || interval < minimumSync {
		return 0, fmt.Errorf("MAIL_SYNC_INTERVAL must be a duration of at least %s, e.g. 2m", minimumSync)
	}
	return interval, nil
}
