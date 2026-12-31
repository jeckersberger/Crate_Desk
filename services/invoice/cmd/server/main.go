package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/config"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/health"
	"github.com/jeckersberger/EquipFlow/pkg/common/logger"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/infrastructure/clients"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/infrastructure/postgres"
)

func main() {
	setDefaults()
	cfg := config.Load()

	log := logger.New(cfg.LogLevel)
	log = logger.WithService(log, "invoice")

	pubKeyPath := cfg.JWTPublicKeyPath
	if _, err := os.Stat(pubKeyPath); os.IsNotExist(err) {
		log.Warn().Str("path", pubKeyPath).Msg("JWT public key not found - generating dev key pair")
		devPubPath, genErr := generateDevPublicKey()
		if genErr != nil {
			log.Fatal().Err(genErr).Msg("failed to generate dev key pair")
		}
		pubKeyPath = devPubPath
		os.Setenv("JWT_PUBLIC_KEY_PATH", pubKeyPath)
		cfg = config.Load()
	}

	ctx := context.Background()
	pool, err := database.NewPool(ctx, cfg.DSN())
	if err != nil {
		log.Fatal().Err(err).Msg("failed to connect to database")
	}
	defer pool.Close()

	if err := database.RunMigrations(ctx, pool, "migrations"); err != nil {
		log.Fatal().Err(err).Msg("failed to run migrations")
	}
	log.Info().Msg("database migrations applied")

	store := postgres.NewStore(pool)
	authURL := envOr("AUTH_BASE_URL", "http://auth:8001")
	company := clients.NewCompany(authURL)
	mailer := clients.NewMailer(envOr("NOTIFICATION_BASE_URL", "http://cratedesk-notification:8015"))

	design := application.NewDesigner(store, clients.NewDetails(authURL, envOr("PROJECT_BASE_URL", "http://cratedesk-project:8003"),
		envOr("INVENTORY_BASE_URL", "http://cratedesk-inventory:8002"), envOr("CUSTOMER_BASE_URL", "http://cratedesk-customer:8019")), log)

	quoteSvc := application.NewQuoteService(store, company, mailer, os.Getenv("PUBLIC_APP_URL"), log).WithDesign(design)
	invoiceH := httphandler.NewInvoiceHandler(application.NewInvoiceService(store, company, mailer, log).WithDesign(design), log)
	quoteH := httphandler.NewQuoteHandler(quoteSvc, log)
	dunningH := httphandler.NewDunningHandler(application.NewDunningService(store, company, mailer, log).WithDesign(design), log)
	bankingH := httphandler.NewBankingHandler(application.NewBankingService(store, log), log)
	datevH := httphandler.NewDatevHandler(application.NewDatevService(store, log), log)
	portalH := httphandler.NewPortalHandler(quoteSvc, log)
	layoutH := httphandler.NewLayoutHandler(application.NewLayoutService(store, company, design), application.NewDocumentService(store, company, mailer, design, log), log)
	healthH := health.Handler(pool, nil)
	livenessH := health.LivenessHandler()

	jwtMW := middleware.JWTAuth(cfg.JWTPublicKeyPath)
	corsMW := middleware.CORS(middleware.CORSConfig{
		AllowedOrigins: cfg.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Tenant-Slug"},
		MaxAge:         86400,
	})
	recoveryMW := middleware.Recovery(log)
	requestIDMW := middleware.RequestID

	router := httphandler.NewRouter(
		invoiceH,
		quoteH,
		dunningH,
		bankingH,
		datevH,
		portalH,
		healthH, livenessH,
		jwtMW, corsMW, recoveryMW, requestIDMW,
		layoutH,
		httphandler.NewDepositHandler(application.NewDepositService(store, company, design, log), log),
	)

	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	if notifications := notify.FromEnv(); notifications != nil {
		notices := application.NewNotices(postgres.NewNoticeRepo(pool), notifications)
		worker := notify.NewWorker(notifications, log).Always(notices.Answers).Every(notices.Overdue)
		quoteSvc.OnAnswer(worker.Wake)
		go worker.Run(workerCtx)
	} else {
		log.Warn().Msg("NOTIFICATION_SERVICE_CREDENTIAL missing: nobody is notified about answered quotes or overdue invoices")
	}

	addr := ":" + cfg.Port
	log.Info().Str("addr", addr).Msg("invoice-service starting")

	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second, // E-Mail-Versand wartet auf den Mailserver
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("server failed")
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("shutting down invoice-service...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("server shutdown error")
	}
	log.Info().Msg("invoice-service stopped")
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func setDefaults() {
	if os.Getenv("DB_NAME") == "" {
		os.Setenv("DB_NAME", "invoice_service")
	}
	if os.Getenv("PORT") == "" {
		os.Setenv("PORT", "8006")
	}
}

func generateDevPublicKey() (string, error) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", fmt.Errorf("generate RSA key: %w", err)
	}

	pubDER, err := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
	if err != nil {
		return "", fmt.Errorf("marshal public key: %w", err)
	}

	pubPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: pubDER,
	})

	pubPath := "/tmp/cratedesk_invoice_public.pem"
	if err := os.WriteFile(pubPath, pubPEM, 0644); err != nil {
		return "", fmt.Errorf("write public key: %w", err)
	}

	os.Stderr.WriteString("[WARN] JWT public key not found - generated dev key at " + pubPath + "\n")
	return pubPath, nil
}
