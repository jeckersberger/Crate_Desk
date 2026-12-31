package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jeckersberger/EquipFlow/pkg/common/config"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/health"
	"github.com/jeckersberger/EquipFlow/pkg/common/logger"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/peer"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/backupcopy"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/github"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/postgres"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/systembackup"
)

func main() {
	// 1. Load configuration with auth-service defaults.
	setDefaults()
	cfg := config.Load()

	// 2. Create logger.
	log := logger.New(cfg.LogLevel)
	log = logger.WithService(log, "auth")

	// 3. Load the persistent RSA key pair (must happen before middleware init).
	privateKey, publicKey, err := loadRSAKeys(cfg.JWTPrivateKeyPath, cfg.JWTPublicKeyPath)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to load RSA keys")
	}

	// 4. Connect to PostgreSQL.
	ctx := context.Background()
	pool, err := database.NewPool(ctx, cfg.DSN())
	if err != nil {
		log.Fatal().Err(err).Msg("failed to connect to database")
	}
	defer pool.Close()

	// One-off command on the server instead of the web service.
	if len(os.Args) > 1 {
		if err := runCommand(ctx, os.Args[1:], pool, privateKey, publicKey); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// 5. Run database migrations.
	if err := database.RunMigrations(ctx, pool, "migrations"); err != nil {
		log.Fatal().Err(err).Msg("failed to run migrations")
	}
	log.Info().Msg("database migrations applied")

	// 6. Connect to Redis.
	redisOpts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Fatal().Msg("failed to parse Redis URL")
	}
	redisClient := redis.NewClient(redisOpts)
	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Warn().Err(err).Msg("Redis not reachable — rate limiting and sessions may be degraded")
	} else {
		log.Info().Msg("Redis connected")
	}
	defer redisClient.Close()

	// 7. Create repositories.
	tenantRepo := postgres.NewTenantRepo(pool)
	userRepo := postgres.NewUserRepo(pool)
	sessionRepo := postgres.NewSessionRepo(pool)
	qrLoginRepo := postgres.NewQRLoginRepo(pool)
	resetRepo := postgres.NewPasswordResetRepo(pool)
	configRepo := postgres.NewConfigRepo(pool)
	setupRepo := postgres.NewSetupRepo(pool)

	// 8. Create application services.
	authSvc := application.NewAuthService(
		userRepo, sessionRepo, qrLoginRepo, resetRepo,
		privateKey, publicKey,
		cfg.JWTAccessExpiry, cfg.JWTRefreshExpiry,
		log,
	)
	userSvc := application.NewUserService(userRepo, log)
	tenantSvc := application.NewTenantService(tenantRepo, log)
	setupSvc := application.NewSetupService(setupRepo, log)
	if token, err := setupSvc.IssueToken(ctx); err != nil {
		log.Fatal().Err(err).Msg("failed to open the first-time setup")
	} else if token != "" {
		log.Warn().Str("setup_token", token).Msg("Ersteinrichtung offen: Setup-Token im Browser eingeben")
	}
	configSvc := application.NewConfigService(configRepo, log)
	smtpH, recoverySvc, codec, err := initOperationalMail(ctx, pool, userRepo, authSvc, configSvc, log)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to initialize operational mail")
	}

	userSvc.SetMailer(recoverySvc)
	automationH := httphandler.NewAutomationHandler(
		application.NewAutomationService(postgres.NewAutomationRepo(pool), authSvc), os.Getenv("MAIL_SERVICE_CREDENTIAL"))

	personalDataSvc := application.NewPersonalDataService(userRepo, postgres.NewPersonalDataRepo(pool), log,
		peer.NewPersonalData(peer.FromEnv("CREW_BASE_URL", "http://cratedesk-crew:8008", "Die Crew-Verwaltung"), "/api/v1/crew"),
		peer.NewPersonalData(peer.FromEnv("PROJECT_BASE_URL", "http://cratedesk-project:8003", "Die Projektverwaltung"), "/api/v1/projects"))

	// 9. Create HTTP handlers.
	authH := httphandler.NewAuthHandler(authSvc, userSvc, tenantRepo, log)
	userH := httphandler.NewUserHandler(userSvc, log)
	tenantH := httphandler.NewTenantHandler(tenantSvc, log)
	logoH := httphandler.NewLogoHandler(application.NewLogoService(postgres.NewLogoRepo(pool), log), log)
	setupH := httphandler.NewSetupHandler(setupSvc, authSvc, log)
	configH := httphandler.NewConfigHandler(configSvc, log)
	retentionDays, err := strconv.Atoi(envDefault("BACKUP_RETENTION_DAYS", "7"))
	if err != nil || retentionDays < 1 {
		log.Fatal().Msg("BACKUP_RETENTION_DAYS must be a positive integer")
	}
	backupManager, err := systembackup.New(systembackup.Config{
		Directory: envDefault("BACKUP_DIR", "/app/backups"),
		Host:      cfg.DBHost, Port: strconv.Itoa(cfg.DBPort), User: cfg.DBUser, Password: cfg.DBPassword,
		RetentionDays: retentionDays,
	})
	if err != nil {
		log.Fatal().Err(err).Msg("failed to initialize backup storage")
	}
	backupSchedule, err := application.ParseBackupSchedule(
		envDefault("BACKUP_DAILY_TIME", "02:30"), envDefault("BACKUP_TIMEZONE", "Europe/Berlin"))
	if err != nil {
		log.Fatal().Err(err).Msg("BACKUP_DAILY_TIME or BACKUP_TIMEZONE is invalid")
	}
	backupScheduler := application.NewBackupScheduler(backupManager, backupSchedule, log)
	backupH := httphandler.NewBackupHandler(backupManager, backupScheduler)
	copyVault := backupcopy.Vault{LocalPath: envDefault("BACKUP_DIR", "/app/backups")}
	if os.Getenv("BACKUP_COPY_PATH") != "" { // Pfad auf dem Server; im Container liegt er immer hier
		copyVault.FolderPath = envDefault("BACKUP_COPY_DIR", "/app/backup-copy")
	}
	backupCopier := application.NewBackupCopier(backupManager, postgres.NewBackupCopyRepo(pool, codec), copyVault, log)
	installed := installedVersion()
	updateChecker := application.NewUpdateChecker(installed,
		github.New("jeckersberger/Crate_Desk", "main"), github.New("jeckersberger/Crate_Desk", "main/scanner-app"),
		envDefault("UPDATE_CHECK", "daily") != "off", log)
	healthH := health.Handler(pool, redisClient)
	livenessH := health.LivenessHandler()

	// 10. Create middleware.
	jwtMW := middleware.JWTAuth(cfg.JWTPublicKeyPath)
	corsMW := middleware.CORS(middleware.CORSConfig{
		AllowedOrigins: cfg.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-Tenant-Slug"},
		MaxAge:         86400,
	})
	rateLimitMW := middleware.RateLimit(middleware.RateLimitConfig{
		MaxRequests: 10,
		Window:      time.Minute,
		Client:      redisClient,
	})
	recoveryLimitMW := middleware.RateLimit(middleware.RateLimitConfig{
		MaxRequests: 10, Window: time.Minute, Client: redisClient, FailClosed: true,
	})
	sessionLimitMW := middleware.RateLimit(middleware.RateLimitConfig{
		MaxRequests: 60, Window: time.Minute, Client: redisClient,
	})
	passwordLimitMW := middleware.RateLimit(middleware.RateLimitConfig{
		MaxRequests: 10, Window: time.Minute, Client: redisClient, Key: middleware.UserKey,
	})
	recoveryMW := middleware.Recovery(log)
	requestIDMW := middleware.RequestID

	// 11. Create router.
	router := httphandler.NewRouter(
		authH, userH, tenantH, setupH, configH,
		healthH, livenessH,
		jwtMW, corsMW, rateLimitMW, recoveryMW, requestIDMW,
		httphandler.RouterOptions{SMTP: smtpH, Automation: automationH, Backup: backupH, BackupCopy: httphandler.NewBackupCopyHandler(backupCopier), RecoveryRateLimit: recoveryLimitMW, SessionRateLimit: sessionLimitMW, PasswordRateLimit: passwordLimitMW, Version: installed, Update: httphandler.NewUpdateHandler(updateChecker), Company: tenantRepo, Logo: logoH, ServiceCredential: os.Getenv("NOTIFICATION_SERVICE_CREDENTIAL"),
			PersonalData: httphandler.PersonalDataRoutes(personalDataSvc)},
	)
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		var workers sync.WaitGroup
		workers.Add(3)
		go func() { defer workers.Done(); updateChecker.Run(workerCtx) }()
		go func() { defer workers.Done(); backupScheduler.Run(workerCtx) }()
		go func() { defer workers.Done(); backupCopier.Run(workerCtx) }()
		recoverySvc.Run(workerCtx)
		workers.Wait()
	}()

	// 12. Start HTTP server.
	addr := ":" + cfg.Port
	log.Info().Str("addr", addr).Msg("auth-service starting")

	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 40 * time.Second,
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

	log.Info().Msg("shutting down auth-service...")
	stopWorker()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("server shutdown error")
	}
	select {
	case <-workerDone:
	case <-shutdownCtx.Done():
		log.Warn().Msg("background worker shutdown deadline reached")
	}
	log.Info().Msg("auth-service stopped")
}

// installedVersion reads the VERSION file of the image; APP_VERSION overrides it.
func installedVersion() string {
	if version := os.Getenv("APP_VERSION"); version != "" {
		return version
	}
	content, err := os.ReadFile("VERSION")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(content))
}

func envDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// setDefaults overrides environment variable defaults for the auth-service.
func setDefaults() {
	if os.Getenv("DB_NAME") == "" {
		os.Setenv("DB_NAME", "auth_service")
	}
	if os.Getenv("PORT") == "" {
		os.Setenv("PORT", "8001")
	}
}
