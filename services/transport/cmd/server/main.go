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
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/application"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/infrastructure/crewclient"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/infrastructure/routing"
)

func main() {
	// 1. Load configuration with transport-service defaults.
	setDefaults()
	cfg := config.Load()

	// 2. Create logger.
	log := logger.New(cfg.LogLevel)
	log = logger.WithService(log, "transport")

	// 3. Load JWT public key (for verifying tokens issued by auth service).
	pubKeyPath := cfg.JWTPublicKeyPath
	if _, err := os.Stat(pubKeyPath); os.IsNotExist(err) {
		log.Warn().Str("path", pubKeyPath).Msg("JWT public key not found — generating dev key pair")
		devPubPath, genErr := generateDevPublicKey()
		if genErr != nil {
			log.Fatal().Err(genErr).Msg("failed to generate dev key pair")
		}
		pubKeyPath = devPubPath
		os.Setenv("JWT_PUBLIC_KEY_PATH", pubKeyPath)
		cfg = config.Load()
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
	vehicleRepo := postgres.NewVehicleRepo(pool)
	orderRepo := postgres.NewOrderRepo(pool)
	itemRepo := postgres.NewItemRepo(pool)
	costRepo := postgres.NewCostRepo(pool)
	eventRepo := postgres.NewEventRepo(pool)
	proofRepo := postgres.NewProofRepo(pool)
	txManager := postgres.NewTxManager(pool)

	// 7. Create application services.
	vehicleSvc := application.NewVehicleService(vehicleRepo, orderRepo, txManager, log)
	orderSvc := application.NewOrderService(application.OrderRepositories{
		Orders: orderRepo, Items: itemRepo, Costs: costRepo, Events: eventRepo, Proofs: proofRepo,
		Vehicles: vehicleRepo, Drivers: crewclient.New(envOr("CREW_BASE_URL", "http://cratedesk-crew:8008")), Tx: txManager,
	}, log)

	// 8. Create HTTP handlers.
	vehicleH := httphandler.NewVehicleHandler(vehicleSvc)
	orderH := httphandler.NewOrderHandler(orderSvc)
	var vault domain.Vault
	if codec, err := maildelivery.NewCodec(os.Getenv("SMTP_ENCRYPTION_KEY")); err != nil {
		log.Warn().Msg("SMTP_ENCRYPTION_KEY is missing: route planning cannot be set up")
	} else {
		vault = codec
	}
	routeH := httphandler.NewRouteHandler(application.NewRouteService(
		postgres.NewRouteAccessRepo(pool), routing.New(envOr("ROUTE_API_URL", routing.DefaultBaseURL)), vault, log)).
		WithCredential(os.Getenv("NOTIFICATION_SERVICE_CREDENTIAL"))
	healthH := health.Handler(pool, nil)
	livenessH := health.LivenessHandler()

	// 9. Create middleware.
	jwtMW := middleware.JWTAuth(cfg.JWTPublicKeyPath)
	corsMW := middleware.CORS(middleware.CORSConfig{
		AllowedOrigins: cfg.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Tenant-Slug"},
		MaxAge:         86400,
	})
	recoveryMW := middleware.Recovery(log)
	requestIDMW := middleware.RequestID

	// 10. Create router.
	router := httphandler.NewRouter(
		vehicleH, orderH, routeH,
		healthH, livenessH,
		jwtMW, corsMW, recoveryMW, requestIDMW,
	)

	// 11. Start HTTP server.
	addr := ":" + cfg.Port
	log.Info().Str("addr", addr).Msg("transport-service starting")

	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("server failed")
		}
	}()

	// 12. Graceful shutdown.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("shutting down transport-service...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("server shutdown error")
	}
	log.Info().Msg("transport-service stopped")
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// setDefaults overrides environment variable defaults for the transport-service.
func setDefaults() {
	if os.Getenv("DB_NAME") == "" {
		os.Setenv("DB_NAME", "transport_service")
	}
	if os.Getenv("PORT") == "" {
		os.Setenv("PORT", "8011")
	}
}

// generateDevPublicKey creates a throwaway 2048-bit RSA key pair and saves the
// public key to a temporary file. Returns the path to the public key PEM file.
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

	pubPath := "/tmp/cratedesk_transport_public.pem"
	if err := os.WriteFile(pubPath, pubPEM, 0644); err != nil {
		return "", fmt.Errorf("write public key: %w", err)
	}

	os.Stderr.WriteString("[WARN] JWT public key not found — generated dev key at " + pubPath + "\n")
	return pubPath, nil
}
