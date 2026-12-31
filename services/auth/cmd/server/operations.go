package main

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/postgres"
	"github.com/rs/zerolog"
)

func initOperationalMail(ctx context.Context, pool *pgxpool.Pool, users domain.UserRepository,
	auth *application.AuthService, config *application.ConfigService, log zerolog.Logger) (*httphandler.SMTPHandler, *application.RecoveryService, *maildelivery.Codec, error) {
	codec, err := maildelivery.NewCodec(os.Getenv("SMTP_ENCRYPTION_KEY"))
	if err != nil {
		return nil, nil, nil, err
	}
	credential := os.Getenv("MAIL_SERVICE_CREDENTIAL")
	if len(credential) < 32 {
		return nil, nil, nil, errors.New("MAIL_SERVICE_CREDENTIAL must contain at least 32 characters")
	}
	smtpRepo := postgres.NewSMTPRepo(pool, codec)
	transport, err := maildelivery.NewGuardedTransport(os.Getenv("MAIL_ALLOWED_PRIVATE_NETWORKS"))
	if err != nil {
		return nil, nil, nil, err
	}
	smtp := application.NewSMTPService(smtpRepo, transport)
	recovery, err := application.NewRecoveryService(users, postgres.NewRecoveryRepo(pool), codec, smtp,
		os.Getenv("PUBLIC_APP_URL"), os.Getenv("PUBLIC_APP_URL_ALLOW_LOCAL_HTTP") == "true", log)
	if err != nil {
		return nil, nil, nil, err
	}
	migrationCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := smtpRepo.MigrateLegacy(migrationCtx); err != nil {
		return nil, nil, nil, errors.New("SMTP legacy configuration migration failed")
	}
	config.SetSMTP(smtp)
	auth.SetRecovery(recovery)
	auth.SetTwoFactor(application.NewTwoFactorService(postgres.NewTwoFactorRepo(pool), codec, log))
	return httphandler.NewSMTPHandler(smtp, credential), recovery, codec, nil
}
