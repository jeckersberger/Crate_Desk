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

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/config"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/health"
	"github.com/jeckersberger/EquipFlow/pkg/common/logger"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/application"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/infrastructure/peers"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/infrastructure/postgres"
)

func main() {
	setDefaults()
	cfg := config.Load()

	log := logger.New(cfg.LogLevel)
	log = logger.WithService(log, "customer")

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

	customerRepo := postgres.NewCustomerRepo(pool)
	contactRepo := postgres.NewContactRepo(pool)
	noteRepo := postgres.NewNoteRepo(pool)

	customerSvc := application.NewCustomerService(customerRepo, log)
	contactSvc := application.NewContactService(contactRepo, noteRepo, log)

	customerH := httphandler.NewCustomerHandler(customerSvc, log)
	contactH := httphandler.NewContactHandler(contactSvc, log)
	healthH := health.Handler(pool, nil)
	livenessH := health.LivenessHandler()

	jwtMW := middleware.JWTAuth(cfg.JWTPublicKeyPath)
	redisOpts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Fatal().Msg("invalid Redis URL")
	}
	redisClient := redis.NewClient(redisOpts)
	defer redisClient.Close()

	shopRepo := postgres.NewShopRepo(pool)
	shopH, shopWorker := webShop(shopRepo, log)
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	go shopWorker.Run(workerCtx)

	corsMW := middleware.CORS(middleware.CORSConfig{
		AllowedOrigins: cfg.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Tenant-Slug", httphandler.OrderTokenHeader},
		MaxAge:         86400,
	})
	recoveryMW := middleware.Recovery(log)
	requestIDMW := middleware.RequestID

	router := httphandler.NewRouter(
		customerH, contactH,
		healthH, livenessH,
		jwtMW, corsMW, recoveryMW, requestIDMW,
		httphandler.PersonalDataRoutes(application.NewPersonalDataService(
			customerRepo, contactRepo, noteRepo, postgres.NewPersonalDataRepo(pool), peers.FromEnv(), log).WithShop(shopRepo)),
		shopH.StaffRoutes,
	)
	shopH.RegisterPublic(router, redisClient)

	addr := ":" + cfg.Port
	log.Info().Str("addr", addr).Msg("customer-service starting")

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

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("shutting down customer-service...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("server shutdown error")
	}
	log.Info().Msg("customer-service stopped")
}

// webShop connects the shop to the other services. Without the shared credential
// it stays closed; removing old personal data runs all the same.
func webShop(repo *postgres.ShopRepo, log zerolog.Logger) (*httphandler.ShopHandler, *notify.Worker) {
	credential, publicURL := os.Getenv("NOTIFICATION_SERVICE_CREDENTIAL"), os.Getenv("PUBLIC_APP_URL")
	var catalog domain.ShopCatalog
	var mailer domain.ShopMailer
	var notices notify.Sender
	if len(credential) >= servicekey.MinLength {
		services := peers.NewShopCatalog(peers.ShopURLsFromEnv(), credential)
		catalog, mailer, notices = services, services, notify.FromEnv()
	} else {
		log.Warn().Msg("NOTIFICATION_SERVICE_CREDENTIAL missing: the web shop stays closed")
	}
	jobs := application.NewShopWorker(repo, catalog, notices, mailer, publicURL, log)
	worker := notify.NewWorker(notices, log).Always(jobs.Notify).Always(jobs.Mail).Always(jobs.Expire)
	return httphandler.NewShopHandler(application.NewShopService(repo, catalog, peers.ShopBookingFromEnv(), worker.Wake, log)), worker
}

func setDefaults() {
	if os.Getenv("DB_NAME") == "" {
		os.Setenv("DB_NAME", "customer_service")
	}
	if os.Getenv("PORT") == "" {
		os.Setenv("PORT", "8019")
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

	pubPath := "/tmp/cratedesk_customer_public.pem"
	if err := os.WriteFile(pubPath, pubPEM, 0644); err != nil {
		return "", fmt.Errorf("write public key: %w", err)
	}

	os.Stderr.WriteString("[WARN] JWT public key not found - generated dev key at " + pubPath + "\n")
	return pubPath, nil
}
