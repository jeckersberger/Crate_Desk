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

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/config"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/health"
	"github.com/jeckersberger/EquipFlow/pkg/common/logger"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/infrastructure/inventoryclient"
	"github.com/jeckersberger/EquipFlow/services/project/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/project/internal/infrastructure/taskclient"
)

func main() {
	setDefaults()
	cfg := config.Load()

	log := logger.New(cfg.LogLevel)
	log = logger.WithService(log, "project")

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
	// Independent preparation commits must remain possible while every primary
	// pool connection is holding a project mutation transaction.
	journalConfig, err := pgxpool.ParseConfig(cfg.DSN())
	if err != nil {
		log.Fatal().Err(err).Msg("invalid reservation journal configuration")
	}
	journalConfig.MaxConns = 4
	journalPool, err := pgxpool.NewWithConfig(ctx, journalConfig)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to create reservation journal pool")
	}
	defer journalPool.Close()
	// Inventory calls the authenticated project GET while a project mutation
	// holds a writer connection. Keep those finite, non-locking master lookups
	// independent of writer and journal capacity to break the callback wait cycle.
	lookupConfig := pool.Config()
	lookupConfig.MaxConns = 4
	lookupConfig.MinConns = 0
	lookupConfig.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	lookupPool, err := pgxpool.NewWithConfig(ctx, lookupConfig)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to create project lookup pool")
	}
	defer lookupPool.Close()

	// Repositories
	projectRepo := postgres.NewProjectRepo(pool, lookupPool)
	peRepo := postgres.NewProjectEquipmentRepo(pool)
	packlistRepo := postgres.NewPacklistRepo(pool, lookupPool, journalPool)
	reservationRepo := postgres.NewReservationRepo(pool, journalPool)

	// Application services
	projectSvc := application.NewProjectService(projectRepo, peRepo, packlistRepo, log)

	// HTTP handlers
	inventoryURL := os.Getenv("INVENTORY_BASE_URL")
	if inventoryURL == "" {
		inventoryURL = "http://cratedesk-inventory:8002"
	}
	packlistSvc := application.NewPacklistService(packlistRepo, projectRepo, log, rental.NewClient(inventoryURL))
	reservationSvc := application.NewReservationService(reservationRepo, projectRepo, log, rental.NewClient(inventoryURL))
	creationSvc := application.NewProjectCreationService(projectRepo, projectRepo, reservationSvc, packlistSvc,
		rental.NewClient(inventoryURL), inventoryclient.New(inventoryURL), log)
	projectH := httphandler.NewProjectHandler(projectSvc, log, rental.NewClient(inventoryURL)).
		WithCreations(creationSvc).WithChecklists(application.NewProjectChecklistService(projectRepo))
	packlistH := httphandler.NewPacklistHandler(packlistSvc, log)
	reservationH := httphandler.NewReservationHandler(reservationSvc, log)
	credential := os.Getenv("NOTIFICATION_SERVICE_CREDENTIAL")
	if credential == "" {
		log.Warn().Msg("NOTIFICATION_SERVICE_CREDENTIAL missing: nobody is notified about new or due tasks")
	}
	taskRepo := postgres.NewTaskRepo(pool)
	taskServices := taskclient.New(taskclient.Config{
		AuthURL:                envOr("AUTH_BASE_URL", "http://cratedesk-auth:8001"),
		CustomerURL:            envOr("CUSTOMER_BASE_URL", "http://cratedesk-customer:8019"),
		InventoryURL:           inventoryURL,
		NotificationURL:        envOr("NOTIFICATION_BASE_URL", "http://cratedesk-notification:8015"),
		NotificationCredential: credential,
	})
	reminder := application.NewTaskReminder(taskRepo, taskServices, log)
	taskH := httphandler.NewTaskHandler(application.NewTaskService(taskRepo, taskServices, reminder.Wake, log))
	healthH := health.Handler(pool, nil)
	livenessH := health.LivenessHandler()

	// Middleware
	jwtMW := middleware.JWTAuth(cfg.JWTPublicKeyPath)
	corsMW := middleware.CORS(middleware.CORSConfig{
		AllowedOrigins: cfg.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Tenant-Slug", "Idempotency-Key"},
		MaxAge:         86400,
	})
	recoveryMW := middleware.Recovery(log)
	requestIDMW := middleware.RequestID

	// Router
	router := httphandler.NewRouter(
		projectH, packlistH, reservationH,
		healthH, livenessH,
		jwtMW, corsMW, recoveryMW, requestIDMW,
		taskH.Routes, httphandler.ProjectOverviewRoutes(projectRepo),
		personaldata.Routes("/api/v1/projects", postgres.NewPersonalDataRepo(pool)),
	)
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	go reminder.Run(workerCtx)
	if sender := notify.FromEnv(); sender != nil {
		go notify.NewWorker(sender, log).Every(application.OverdueTasks(taskRepo)).Run(workerCtx)
	}

	addr := ":" + cfg.Port
	log.Info().Str("addr", addr).Msg("project-service starting")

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

	log.Info().Msg("shutting down project-service...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("server shutdown error")
	}
	log.Info().Msg("project-service stopped")
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func setDefaults() {
	if os.Getenv("DB_NAME") == "" {
		os.Setenv("DB_NAME", "project_service")
	}
	if os.Getenv("PORT") == "" {
		os.Setenv("PORT", "8003")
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

	pubPath := "/tmp/cratedesk_project_public.pem"
	if err := os.WriteFile(pubPath, pubPEM, 0644); err != nil {
		return "", fmt.Errorf("write public key: %w", err)
	}

	os.Stderr.WriteString("[WARN] JWT public key not found — generated dev key at " + pubPath + "\n")
	return pubPath, nil
}
