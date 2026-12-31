package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/config"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/health"
	"github.com/jeckersberger/EquipFlow/pkg/common/logger"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/authclient"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/infrastructure/reportingclient"
)

func main() {
	// 1. Load configuration with notification-service defaults.
	setDefaults()
	cfg := config.Load()

	// 2. Create logger.
	log := logger.New(cfg.LogLevel)
	log = logger.WithService(log, "notification")

	// 3. Load JWT public key (for verifying tokens issued by auth service).
	if _, err := os.Stat(cfg.JWTPublicKeyPath); err != nil {
		log.Fatal().Msg("Persisted JWT public key is required")
	}

	// 4. Connect to PostgreSQL.
	ctx := context.Background()
	pool, err := database.NewPool(ctx, cfg.DSN())
	if err != nil {
		log.Fatal().Err(err).Msg("failed to connect to database")
	}
	defer pool.Close()

	// 5. Run database migrations.
	if err := database.RunMigrations(ctx, pool, "migrations"); err != nil {
		log.Fatal().Err(err).Msg("failed to run migrations")
	}
	log.Info().Msg("database migrations applied")

	// 6. Create repositories.
	notifRepo := postgres.NewNotificationRepo(pool)
	prefRepo := postgres.NewPreferenceRepo(pool)

	// 7. Create application services.
	notifSvc := application.NewNotificationService(notifRepo, log)
	prefSvc := application.NewPreferenceService(prefRepo, log)
	provider, err := maildelivery.NewRemoteProvider(os.Getenv("AUTH_INTERNAL_URL"), os.Getenv("MAIL_SERVICE_CREDENTIAL"))
	if err != nil {
		log.Fatal().Err(err).Msg("SMTP provider configuration invalid")
	}
	tenantTransport, err := maildelivery.NewGuardedTransport(os.Getenv("MAIL_ALLOWED_PRIVATE_NETWORKS"))
	if err != nil {
		log.Fatal().Err(err).Msg("SMTP transport configuration invalid")
	}
	emailSvc := application.NewTenantEmailService(provider, tenantTransport)

	// 8. Create WebSocket hub.
	wsHub := httphandler.NewWSHub(log)
	go wsHub.Run()
	notifSvc.OnCreated(wsHub.BroadcastToUser)
	log.Info().Msg("WebSocket hub started")

	mailH, mailSync, err := newMailModule(pool, application.NewMailNotifier(notifSvc, prefSvc, emailSvc, log), log)
	if err != nil {
		log.Fatal().Err(err).Msg("mail module configuration invalid")
	}
	syncCtx, stopSync := context.WithCancel(ctx)
	defer stopSync()
	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		mailSync.Run(syncCtx)
	}()

	// 9. Create HTTP handlers.
	notifH := httphandler.NewNotificationHandler(notifSvc, log)
	automation := authclient.New(os.Getenv("AUTH_INTERNAL_URL"), os.Getenv("MAIL_SERVICE_CREDENTIAL"))
	delivery := application.NewDeliveryService(notifSvc, prefSvc, automation)
	if !notifH.AcceptInternalCalls(os.Getenv("NOTIFICATION_SERVICE_CREDENTIAL"), delivery) {
		log.Warn().Msg("NOTIFICATION_SERVICE_CREDENTIAL missing or shorter than 32 characters: other services can only notify on behalf of admins and managers")
	}
	prefH := httphandler.NewPreferenceHandler(prefSvc, log)
	emailH := httphandler.NewEmailHandler(emailSvc, log)
	wsH := httphandler.NewWSHandler(wsHub, log, cfg.CORSOrigins)
	healthH := health.Handler(pool, nil)
	livenessH := health.LivenessHandler()

	// Überfällige Rückgaben kennt nur die Auswertung; sie liest dafür Lager und Projekte.
	returns := application.NewReturnsReminder(automation, reportingclient.New(envOr("REPORTING_BASE_URL", "http://cratedesk-reporting:8016")))
	go notify.NewWorker(delivery, log).Every(returns.Daily).Run(syncCtx)

	// 10. Create middleware.
	jwtMW := middleware.JWTAuth(cfg.JWTPublicKeyPath)
	corsMW := middleware.CORS(middleware.CORSConfig{
		AllowedOrigins: cfg.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Tenant-Slug"},
		MaxAge:         86400,
	})
	recoveryMW := middleware.Recovery(log)
	requestIDMW := middleware.RequestID

	// 11. Create router.
	router := httphandler.NewRouter(
		notifH, prefH, emailH, wsH,
		healthH, livenessH,
		jwtMW, corsMW, recoveryMW, requestIDMW,
		mailH.Routes,
	)

	// 12. Start HTTP server.
	addr := ":" + cfg.Port
	log.Info().Str("addr", addr).Msg("notification-service starting")

	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("server failed")
		}
	}()

	// 13. Graceful shutdown.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("shutting down notification-service...")
	stopSync()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("server shutdown error")
	}
	select {
	case <-syncDone:
	case <-shutdownCtx.Done():
	}
	log.Info().Msg("notification-service stopped")
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// setDefaults overrides environment variable defaults for the notification-service.
func setDefaults() {
	if os.Getenv("DB_NAME") == "" {
		os.Setenv("DB_NAME", "notification_service")
	}
	if os.Getenv("PORT") == "" {
		os.Setenv("PORT", "8015")
	}
}
